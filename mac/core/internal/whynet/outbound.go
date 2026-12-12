package whynet

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/dialer"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	singbufio "github.com/sagernet/sing/common/bufio"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

const Type = "whynet"

type Options struct {
	option.DialerOptions
	option.ServerOptions
	UDPPort   uint16 `json:"udp_port,omitempty"`
	Token     string `json:"token"`
	Mode      string `json:"mode,omitempty"`
	SNI       string `json:"sni,omitempty"`
	Insecure  bool   `json:"insecure,omitempty"`
	PinSHA256 string `json:"pin_sha256,omitempty"`
	UpMbps    uint32 `json:"up_mbps,omitempty"`
	DownMbps  uint32 `json:"down_mbps,omitempty"`
}

func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[Options](registry, Type, NewOutbound)
}

var _ adapter.InterfaceUpdateListener = (*Outbound)(nil)

type Outbound struct {
	outbound.Adapter
	dialer N.Dialer
	opts   Options

	baseCtx    context.Context
	baseCancel context.CancelFunc

	connectMu sync.Mutex
	mu        sync.Mutex
	client    *hybridClient
	closed    bool
}

func NewOutbound(ctx context.Context, _ adapter.Router, _ log.ContextLogger, tag string, opts Options) (adapter.Outbound, error) {
	if opts.Server == "" || opts.ServerPort == 0 {
		return nil, errors.New("whynet outbound requires server and server_port")
	}
	if opts.Token == "" {
		return nil, errors.New("whynet outbound requires token")
	}
	outboundDialer, err := dialer.New(ctx, opts.DialerOptions, opts.ServerIsDomain())
	if err != nil {
		return nil, err
	}
	baseCtx, baseCancel := context.WithCancel(context.Background())
	return &Outbound{
		Adapter:    outbound.NewAdapterWithDialerOptions(Type, tag, []string{N.NetworkTCP, N.NetworkUDP}, opts.DialerOptions),
		dialer:     outboundDialer,
		opts:       opts,
		baseCtx:    baseCtx,
		baseCancel: baseCancel,
	}, nil
}

func (o *Outbound) ensureClient(ctx context.Context) (*hybridClient, error) {
	// Fast path: reuse existing healthy session without contending on connectMu.
	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		return nil, net.ErrClosed
	}
	if o.client != nil && o.client.hasHealthyLane() {
		c := o.client
		o.mu.Unlock()
		return c, nil
	}
	o.mu.Unlock()

	// Slow path: serialize connection setup so concurrent dials share one WhyNet session.
	o.connectMu.Lock()
	defer o.connectMu.Unlock()

	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		return nil, net.ErrClosed
	}
	if o.client != nil && o.client.hasHealthyLane() {
		c := o.client
		o.mu.Unlock()
		return c, nil
	}
	if o.client != nil {
		_ = o.client.close()
		o.client = nil
	}
	o.mu.Unlock()

	cli, err := newHybridClient(o.dialer, o.opts)
	if err != nil {
		return nil, err
	}
	// Always bound handshake timeout AND cancel immediately when Outbound.Close() fires.
	dialCtx, cancel := context.WithTimeout(o.baseCtx, 10*time.Second)
	defer cancel()
	stopWatch := context.AfterFunc(ctx, cancel)
	defer stopWatch()
	if err := cli.connect(dialCtx); err != nil {
		_ = cli.close()
		return nil, err
	}

	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		_ = cli.close()
		return nil, net.ErrClosed
	}
	o.client = cli
	o.mu.Unlock()
	return cli, nil
}

func (o *Outbound) invalidateClient(cli *hybridClient) {
	o.mu.Lock()
	if o.client == cli {
		o.client = nil
	}
	o.mu.Unlock()
	if cli != nil {
		_ = cli.close()
	}
}

// InterfaceUpdated implements adapter.InterfaceUpdateListener so sing-box resets
// stale WhyNet sockets immediately when Android switches Wi-Fi <-> 5G/4G or wakes up.
func (o *Outbound) Start(stage adapter.StartStage, scope *adapter.Scope) error {
	if stage != adapter.StartStateInitialize {
		return nil
	}
	scope.Add(o.Close)
	return nil
}

func (o *Outbound) InterfaceUpdated(_ context.Context) {
	o.mu.Lock()
	c := o.client
	o.client = nil
	o.mu.Unlock()
	if c != nil {
		_ = c.close()
	}
}

func (o *Outbound) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	switch N.NetworkName(network) {
	case N.NetworkTCP:
		cli, err := o.ensureClient(ctx)
		if err != nil {
			return nil, err
		}
		conn, err := cli.openTCP(ctx, destination.String())
		if err == nil {
			return conn, nil
		}
		// If the session broke mid-dial (e.g. after disconnect/sleep/NAT drop), transparently reconnect once!
		var remErr *remoteOpenError
		if errors.As(err, &remErr) || ctx.Err() != nil {
			return nil, err
		}
		o.invalidateClient(cli)
		cli, err = o.ensureClient(ctx)
		if err != nil {
			return nil, err
		}
		return cli.openTCP(ctx, destination.String())
	case N.NetworkUDP:
		conn, err := o.ListenPacket(ctx, destination)
		if err != nil {
			return nil, err
		}
		return singbufio.NewBindPacketConn(conn, destination), nil
	default:
		return nil, fmt.Errorf("whynet DialContext unsupported network: %s", network)
	}
}

func (o *Outbound) ListenPacket(ctx context.Context, _ M.Socksaddr) (net.PacketConn, error) {
	cli, err := o.ensureClient(ctx)
	if err != nil {
		return nil, err
	}
	return cli.listenUDP(), nil
}

func (o *Outbound) Close() error {
	if o.baseCancel != nil {
		o.baseCancel()
	}
	o.mu.Lock()
	o.closed = true
	c := o.client
	o.client = nil
	o.mu.Unlock()
	if c != nil {
		return c.close()
	}
	return nil
}
