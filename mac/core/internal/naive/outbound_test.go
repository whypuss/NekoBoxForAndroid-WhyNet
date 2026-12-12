package naive

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"io"
	"math/big"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"golang.org/x/net/http2"
)

type stdDialer struct{}

func (stdDialer) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, destination.String())
}

func (stdDialer) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	return net.ListenPacket("udp", "")
}

func makeTestCert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestNaiveOutboundRegistration(t *testing.T) {
	reg := outbound.NewRegistry()
	RegisterOutbound(reg)
	if _, ok := reg.CreateOptions(Type); !ok {
		t.Fatal("naive outbound not registered")
	}
}

func TestNaiveH2PaddingRoundTrip(t *testing.T) {
	cert := makeTestCert(t)
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:secret"))

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "method", http.StatusBadRequest)
			return
		}
		if r.Header.Get("Padding") == "" {
			http.Error(w, "missing padding", http.StatusBadRequest)
			return
		}
		if r.Header.Get("Proxy-Authorization") != wantAuth {
			http.Error(w, "auth", http.StatusProxyAuthRequired)
			return
		}
		w.Header().Set("Padding", generatePaddingHeader())
		w.WriteHeader(http.StatusOK)
		flusher := w.(http.Flusher)
		flusher.Flush()

		// Read 10 chunks (crossing the 8-frame padding boundary) and echo back with server-side padding.
		for i := 0; i < 10; i++ {
			var payload []byte
			if i < paddingCount {
				var hdr [3]byte
				if _, err := io.ReadFull(r.Body, hdr[:]); err != nil {
					return
				}
				origSize := int(binary.BigEndian.Uint16(hdr[:2]))
				padSize := int(hdr[2])
				payload = make([]byte, origSize)
				if _, err := io.ReadFull(r.Body, payload); err != nil {
					return
				}
				if padSize > 0 {
					if _, err := io.CopyN(io.Discard, r.Body, int64(padSize)); err != nil {
						return
					}
				}
			} else {
				buf := make([]byte, 16)
				n, err := r.Body.Read(buf)
				if err != nil {
					return
				}
				payload = buf[:n]
			}

			if i < paddingCount {
				pad := 7
				frame := make([]byte, 3+len(payload)+pad)
				binary.BigEndian.PutUint16(frame[:2], uint16(len(payload)))
				frame[2] = byte(pad)
				copy(frame[3:], payload)
				_, _ = w.Write(frame)
			} else {
				_, _ = w.Write(payload)
			}
			flusher.Flush()
		}
	})

	srv := &http.Server{
		Handler: handler,
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{cert},
			NextProtos:   []string{http2.NextProtoTLS},
		},
	}
	_ = http2.ConfigureServer(srv, &http2.Server{})

	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tlsLn := tls.NewListener(rawLn, srv.TLSConfig)
	defer tlsLn.Close()
	go srv.Serve(tlsLn)

	addr := rawLn.Addr().(*net.TCPAddr)
	ob, err := newOutboundWithDialer(nil, "naive-h2-test", stdDialer{}, Options{
		ServerOptions: option.ServerOptions{
			Server:     "127.0.0.1",
			ServerPort: uint16(addr.Port),
		},
		Proto:    "https",
		Username: "alice",
		Password: "secret",
		SNI:      "localhost",
		Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ob.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, err := ob.DialContext(ctx, N.NetworkTCP, M.ParseSocksaddrHostPort("example.com", 443))
	if err != nil {
		t.Fatalf("DialContext: %v", err)
	}
	defer c.Close()

	for i := 0; i < 10; i++ {
		msg := bytes.Repeat([]byte{byte('a' + i)}, 16)
		if _, err := c.Write(msg); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
		got := make([]byte, len(msg))
		if _, err := io.ReadFull(c, got); err != nil {
			t.Fatalf("read %d: %v", i, err)
		}
		if !bytes.Equal(got, msg) {
			t.Fatalf("chunk %d mismatch: got %q want %q", i, got, msg)
		}
	}
}
