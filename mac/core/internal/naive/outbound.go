package naive

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	utls "github.com/metacubex/utls"
	"github.com/sagernet/quic-go"
	"github.com/sagernet/quic-go/congestion"
	"github.com/sagernet/quic-go/http3"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/dialer"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	bbr2 "github.com/sagernet/sing-quic/congestion_meta2"
	"github.com/sagernet/sing/common"
	singbufio "github.com/sagernet/sing/common/bufio"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/logger"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/common/uot"
	"golang.org/x/net/http2"
)

const (
	Type         = "naive"
	paddingCount = 8
)

type Options struct {
	option.DialerOptions
	option.ServerOptions
	Proto                 string            `json:"proto,omitempty"` // "https" (H2) or "quic" (H3)
	Username              string            `json:"username,omitempty"`
	Password              string            `json:"password,omitempty"`
	SNI                   string            `json:"sni,omitempty"`
	Certificates          string            `json:"certificates,omitempty"`
	ExtraHeaders          map[string]string `json:"extra_headers,omitempty"`
	Insecure              bool              `json:"insecure,omitempty"`
	QUICCongestionControl string            `json:"quic_congestion_control,omitempty"`
	UDPOverTCP            bool              `json:"udp_over_tcp,omitempty"`
}

func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[Options](registry, Type, NewOutbound)
}

var _ adapter.InterfaceUpdateListener = (*Outbound)(nil)

type Outbound struct {
	outbound.Adapter
	logger    logger.ContextLogger
	dialer    N.Dialer
	opts      Options
	server    M.Socksaddr
	sni       string
	authHdr   string
	rootCAs   *x509.CertPool
	uotClient *uot.Client

	mu     sync.Mutex
	h2Conn *http2.ClientConn
	h3Tr   *http3.Transport
	h3Conn *http3.ClientConn
	qConn  *quic.Conn
	qTr    *quic.Transport
	qPkt   net.PacketConn
	closed bool
}

func NewOutbound(ctx context.Context, _ adapter.Router, logger log.ContextLogger, tag string, opts Options) (adapter.Outbound, error) {
	if opts.Server == "" || opts.ServerPort == 0 {
		return nil, errors.New("naive outbound requires server and server_port")
	}
	outboundDialer, err := dialer.New(ctx, opts.DialerOptions, opts.ServerIsDomain())
	if err != nil {
		return nil, err
	}
	return newOutboundWithDialer(logger, tag, outboundDialer, opts)
}

func newOutboundWithDialer(logger logger.ContextLogger, tag string, outboundDialer N.Dialer, opts Options) (*Outbound, error) {
	sni := strings.TrimSpace(opts.SNI)
	if sni == "" {
		sni = opts.Server
	}
	var authHdr string
	if opts.Username != "" || opts.Password != "" {
		authHdr = "Basic " + base64.StdEncoding.EncodeToString([]byte(opts.Username+":"+opts.Password))
	}
	var rootCAs *x509.CertPool
	if pemText := strings.TrimSpace(opts.Certificates); pemText != "" {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM([]byte(pemText)) {
			return nil, errors.New("naive: invalid certificate PEM")
		}
		rootCAs = pool
	}

	networks := []string{N.NetworkTCP}
	if opts.UDPOverTCP {
		networks = []string{N.NetworkTCP, N.NetworkUDP}
	}

	ob := &Outbound{
		Adapter: outbound.NewAdapterWithDialerOptions(Type, tag, networks, opts.DialerOptions),
		logger:  logger,
		dialer:  outboundDialer,
		opts:    opts,
		server:  opts.ServerOptions.Build(),
		sni:     sni,
		authHdr: authHdr,
		rootCAs: rootCAs,
	}
	if opts.UDPOverTCP {
		ob.uotClient = &uot.Client{
			Dialer:  &tcpOnlyDialer{ob},
			Version: uot.Version,
		}
	}
	return ob, nil
}

type tcpOnlyDialer struct {
	o *Outbound
}

func (d *tcpOnlyDialer) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	return d.o.dialTCP(ctx, destination)
}

func (d *tcpOnlyDialer) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	return nil, os.ErrInvalid
}

func (o *Outbound) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	switch N.NetworkName(network) {
	case N.NetworkTCP:
		if o.logger != nil {
			o.logger.InfoContext(ctx, "naive outbound connection to ", destination)
		}
		return o.dialTCP(ctx, destination)
	case N.NetworkUDP:
		if o.uotClient != nil {
			return o.uotClient.DialContext(ctx, network, destination)
		}
		return nil, E.New("naive: UDP requires udp_over_tcp enabled")
	default:
		return nil, E.Extend(N.ErrUnknownNetwork, network)
	}
}

func (o *Outbound) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	if o.uotClient != nil {
		return o.uotClient.ListenPacket(ctx, destination)
	}
	return nil, E.New("naive: UDP requires udp_over_tcp enabled")
}

func (o *Outbound) Start(stage adapter.StartStage, scope *adapter.Scope) error {
	if stage != adapter.StartStateInitialize {
		return nil
	}
	scope.Add(o.Close)
	return nil
}

func (o *Outbound) InterfaceUpdated(_ context.Context) {
	o.resetConns()
}

func (o *Outbound) Close() error {
	o.mu.Lock()
	o.closed = true
	o.mu.Unlock()
	o.resetConns()
	return nil
}

func (o *Outbound) resetConns() {
	o.mu.Lock()
	h2c := o.h2Conn
	o.h2Conn = nil
	qc := o.qConn
	o.qConn = nil
	qt := o.qTr
	o.qTr = nil
	qp := o.qPkt
	o.qPkt = nil
	o.h3Conn = nil
	o.h3Tr = nil
	o.mu.Unlock()

	if h2c != nil {
		_ = h2c.Close()
	}
	if qc != nil {
		_ = qc.CloseWithError(0, "reset")
	}
	if qt != nil {
		_ = qt.Close()
	}
	if qp != nil {
		_ = qp.Close()
	}
}

func (o *Outbound) dialTCP(ctx context.Context, destination M.Socksaddr) (net.Conn, error) {
	if strings.EqualFold(o.opts.Proto, "quic") {
		return o.dialH3(ctx, destination)
	}
	return o.dialH2(ctx, destination)
}

func (o *Outbound) getH2Conn(ctx context.Context) (*http2.ClientConn, error) {
	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		return nil, net.ErrClosed
	}
	if o.h2Conn != nil && o.h2Conn.CanTakeNewRequest() {
		c := o.h2Conn
		o.mu.Unlock()
		return c, nil
	}
	o.mu.Unlock()

	rawConn, err := o.dialer.DialContext(ctx, N.NetworkTCP, o.server)
	if err != nil {
		return nil, fmt.Errorf("naive dial tcp %s: %w", o.server, err)
	}

	var tlsConn net.Conn
	if o.opts.Insecure || o.rootCAs != nil {
		cfg := &tls.Config{
			ServerName:         o.sni,
			NextProtos:         []string{http2.NextProtoTLS},
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: o.opts.Insecure,
			RootCAs:            o.rootCAs,
		}
		tc := tls.Client(rawConn, cfg)
		if err := tc.HandshakeContext(ctx); err != nil {
			_ = rawConn.Close()
			return nil, fmt.Errorf("naive tls handshake: %w", err)
		}
		tlsConn = tc
	} else {
		uc := utls.UClient(rawConn, &utls.Config{
			ServerName: o.sni,
			NextProtos: []string{http2.NextProtoTLS},
		}, utls.HelloChrome_Auto)
		if err := uc.HandshakeContext(ctx); err != nil {
			_ = rawConn.Close()
			return nil, fmt.Errorf("naive utls handshake: %w", err)
		}
		tlsConn = uc
	}

	tr := &http2.Transport{
		AllowHTTP:       false,
		ReadIdleTimeout: 30 * time.Second,
		PingTimeout:     15 * time.Second,
	}
	cc, err := tr.NewClientConn(tlsConn)
	if err != nil {
		_ = tlsConn.Close()
		return nil, fmt.Errorf("naive h2 client conn: %w", err)
	}

	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		_ = cc.Close()
		return nil, net.ErrClosed
	}
	old := o.h2Conn
	o.h2Conn = cc
	o.mu.Unlock()
	if old != nil && !old.CanTakeNewRequest() {
		_ = old.Close()
	}
	return cc, nil
}

func (o *Outbound) dialH2(ctx context.Context, destination M.Socksaddr) (net.Conn, error) {
	cc, err := o.getH2Conn(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := o.doConnect(ctx, cc.RoundTrip, destination)
	if err != nil {
		// Retry once on a fresh H2 connection if the pooled connection went stale.
		o.mu.Lock()
		if o.h2Conn == cc {
			o.h2Conn = nil
		}
		o.mu.Unlock()
		_ = cc.Close()

		cc2, err2 := o.getH2Conn(ctx)
		if err2 != nil {
			return nil, err
		}
		return o.doConnect(ctx, cc2.RoundTrip, destination)
	}
	return conn, nil
}

func (o *Outbound) getH3Conn(ctx context.Context) (*http3.ClientConn, error) {
	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		return nil, net.ErrClosed
	}
	if o.h3Conn != nil && o.qConn != nil && o.qConn.Context().Err() == nil {
		c := o.h3Conn
		o.mu.Unlock()
		return c, nil
	}
	o.mu.Unlock()

	udpConn, err := o.dialer.DialContext(ctx, N.NetworkUDP, o.server)
	if err != nil {
		return nil, fmt.Errorf("naive dial udp %s: %w", o.server, err)
	}
	if rc, ok := common.Cast[interface{ SetReadBuffer(int) error }](udpConn); ok {
		_ = rc.SetReadBuffer(7 * 1024 * 1024)
	}
	if wc, ok := common.Cast[interface{ SetWriteBuffer(int) error }](udpConn); ok {
		_ = wc.SetWriteBuffer(7 * 1024 * 1024)
	}
	pktConn := singbufio.NewUnbindPacketConn(udpConn)
	qTr := &quic.Transport{Conn: pktConn}

	tlsConf := &tls.Config{
		ServerName:         o.sni,
		NextProtos:         []string{http3.NextProtoH3},
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: o.opts.Insecure,
		RootCAs:            o.rootCAs,
	}
	qCfg := &quic.Config{
		HandshakeIdleTimeout:           10 * time.Second,
		MaxIdleTimeout:                 45 * time.Second,
		KeepAlivePeriod:                15 * time.Second,
		InitialStreamReceiveWindow:     8 * 1024 * 1024,
		MaxStreamReceiveWindow:         32 * 1024 * 1024,
		InitialConnectionReceiveWindow: 16 * 1024 * 1024,
		MaxConnectionReceiveWindow:     64 * 1024 * 1024,
	}
	qConn, err := qTr.Dial(ctx, udpConn.RemoteAddr(), tlsConf, qCfg)
	if err != nil {
		_ = qTr.Close()
		_ = pktConn.Close()
		return nil, fmt.Errorf("naive quic dial %s: %w", o.server, err)
	}

	ccAlg := strings.ToLower(strings.TrimSpace(o.opts.QUICCongestionControl))
	if ccAlg == "" || ccAlg == "bbr" || ccAlg == "bbr2" {
		qConn.SetCongestionControl(bbr2.NewBbrSenderWithProfile(
			congestion.ByteCount(1280),
			bbr2.ProfileStandard,
		))
	}

	h3Tr := &http3.Transport{DisableCompression: true}
	h3Conn := h3Tr.NewClientConn(qConn)

	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		_ = qConn.CloseWithError(0, "closed")
		_ = qTr.Close()
		_ = pktConn.Close()
		return nil, net.ErrClosed
	}
	oldQ, oldTr, oldPkt := o.qConn, o.qTr, o.qPkt
	o.qConn, o.qTr, o.qPkt = qConn, qTr, pktConn
	o.h3Tr, o.h3Conn = h3Tr, h3Conn
	o.mu.Unlock()

	if oldQ != nil {
		_ = oldQ.CloseWithError(0, "replaced")
	}
	if oldTr != nil {
		_ = oldTr.Close()
	}
	if oldPkt != nil {
		_ = oldPkt.Close()
	}
	return h3Conn, nil
}

func (o *Outbound) dialH3(ctx context.Context, destination M.Socksaddr) (net.Conn, error) {
	h3c, err := o.getH3Conn(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := o.doConnect(ctx, h3c.RoundTrip, destination)
	if err != nil {
		o.resetConns()
		h3c2, err2 := o.getH3Conn(ctx)
		if err2 != nil {
			return nil, err
		}
		return o.doConnect(ctx, h3c2.RoundTrip, destination)
	}
	return conn, nil
}

func (o *Outbound) doConnect(ctx context.Context, roundTrip func(*http.Request) (*http.Response, error), destination M.Socksaddr) (net.Conn, error) {
	pr, pw := io.Pipe()
	authority := destination.String()
	hdr := make(http.Header)
	hdr.Set("Padding", generatePaddingHeader())
	hdr.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36")
	if o.authHdr != "" {
		hdr.Set("Proxy-Authorization", o.authHdr)
	}
	for k, v := range o.opts.ExtraHeaders {
		if k != "" {
			hdr.Set(k, v)
		}
	}

	req := &http.Request{
		Method: http.MethodConnect,
		URL:    &url.URL{Host: authority},
		Host:   authority,
		Header: hdr,
		Body:   pr,
	}
	// Detach stream lifetime from dial context after handshake completes by
	// watching ctx cancellation only during RoundTrip.
	reqCtx, reqCancel := context.WithCancel(context.Background())
	stopWatch := context.AfterFunc(ctx, func() {
		reqCancel()
	})
	req = req.WithContext(reqCtx)

	resp, err := roundTrip(req)
	stopWatch()
	if err != nil {
		reqCancel()
		_ = pw.Close()
		_ = pr.Close()
		return nil, fmt.Errorf("naive CONNECT %s: %w", authority, err)
	}
	if resp.StatusCode != http.StatusOK {
		reqCancel()
		_ = resp.Body.Close()
		_ = pw.Close()
		_ = pr.Close()
		return nil, fmt.Errorf("naive CONNECT %s: unexpected HTTP %d", authority, resp.StatusCode)
	}

	usePadding := resp.Header.Get("Padding") != ""
	return &naiveStreamConn{
		reader:     resp.Body,
		writer:     pw,
		cancel:     reqCancel,
		remoteAddr: destination,
		usePadding: usePadding,
	}, nil
}

func generatePaddingHeader() string {
	var b [9]byte
	_, _ = rand.Read(b[:])
	paddingLen := int(b[0]%32) + 30
	padding := make([]byte, paddingLen)
	bits := binary.LittleEndian.Uint64(b[1:])
	const nonHuffman = "!#$()+<>?@[]^`{}"
	for i := 0; i < 16; i++ {
		padding[i] = nonHuffman[bits&15]
		bits >>= 4
	}
	for i := 16; i < paddingLen; i++ {
		padding[i] = '~'
	}
	return string(padding)
}

type naiveStreamConn struct {
	reader     io.ReadCloser
	writer     *io.PipeWriter
	cancel     context.CancelFunc
	remoteAddr net.Addr
	usePadding bool

	readMu           sync.Mutex
	readPadding      int
	readRemaining    int
	paddingRemaining int

	writeMu      sync.Mutex
	writePadding int
}

func (c *naiveStreamConn) Read(p []byte) (int, error) {
	if !c.usePadding {
		return c.reader.Read(p)
	}
	c.readMu.Lock()
	defer c.readMu.Unlock()

	if c.readRemaining > 0 {
		if len(p) > c.readRemaining {
			p = p[:c.readRemaining]
		}
		n, err := c.reader.Read(p)
		c.readRemaining -= n
		return n, err
	}
	if c.paddingRemaining > 0 {
		if _, err := io.CopyN(io.Discard, c.reader, int64(c.paddingRemaining)); err != nil {
			return 0, err
		}
		c.paddingRemaining = 0
	}
	if c.readPadding < paddingCount {
		var hdr [3]byte
		if _, err := io.ReadFull(c.reader, hdr[:]); err != nil {
			return 0, err
		}
		origSize := int(binary.BigEndian.Uint16(hdr[:2]))
		padSize := int(hdr[2])
		c.readPadding++
		if origSize == 0 {
			if padSize > 0 {
				if _, err := io.CopyN(io.Discard, c.reader, int64(padSize)); err != nil {
					return 0, err
				}
			}
			return 0, nil
		}
		if len(p) > origSize {
			p = p[:origSize]
		}
		n, err := c.reader.Read(p)
		c.readRemaining = origSize - n
		c.paddingRemaining = padSize
		return n, err
	}
	return c.reader.Read(p)
}

func (c *naiveStreamConn) Write(p []byte) (int, error) {
	if !c.usePadding {
		return c.writer.Write(p)
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	total := 0
	for len(p) > 0 {
		if c.writePadding >= paddingCount {
			n, err := c.writer.Write(p)
			return total + n, err
		}
		chunk := p
		if len(chunk) > 65535 {
			chunk = p[:65535]
		}
		var rb [1]byte
		_, _ = rand.Read(rb[:])
		padSize := int(rb[0])
		frame := make([]byte, 3+len(chunk)+padSize)
		binary.BigEndian.PutUint16(frame[:2], uint16(len(chunk)))
		frame[2] = byte(padSize)
		copy(frame[3:], chunk)
		if _, err := c.writer.Write(frame); err != nil {
			return total, err
		}
		c.writePadding++
		total += len(chunk)
		p = p[len(chunk):]
	}
	return total, nil
}

func (c *naiveStreamConn) Close() error {
	c.cancel()
	_ = c.writer.Close()
	return c.reader.Close()
}

func (c *naiveStreamConn) LocalAddr() net.Addr                { return M.Socksaddr{} }
func (c *naiveStreamConn) RemoteAddr() net.Addr               { return c.remoteAddr }
func (c *naiveStreamConn) SetDeadline(t time.Time) error      { return nil }
func (c *naiveStreamConn) SetReadDeadline(t time.Time) error  { return nil }
func (c *naiveStreamConn) SetWriteDeadline(t time.Time) error { return nil }
