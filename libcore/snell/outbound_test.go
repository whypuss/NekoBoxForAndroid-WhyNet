package snell

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"libcore/snell/protocol/snellv5"
	"libcore/snell/protocol/snellv6"

	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

type echoSnellHandler struct{}

func (echoSnellHandler) NewConnectionEx(ctx context.Context, conn net.Conn, source M.Socksaddr, destination M.Socksaddr, onClose N.CloseHandlerFunc) {
	defer func() {
		_ = conn.Close()
		if onClose != nil {
			onClose(nil)
		}
	}()
	_, _ = io.Copy(conn, conn)
}

func (echoSnellHandler) NewPacketConnectionEx(ctx context.Context, conn N.PacketConn, source M.Socksaddr, destination M.Socksaddr, onClose N.CloseHandlerFunc) {
	_ = conn.Close()
	if onClose != nil {
		onClose(nil)
	}
}

type stdDialer struct{}

func (stdDialer) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, destination.String())
}

func (stdDialer) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	return net.ListenPacket("udp", "")
}

func TestSnellOutboundRegistration(t *testing.T) {
	reg := outbound.NewRegistry()
	RegisterOutbound(reg)
	if _, ok := reg.CreateOptions(Type); !ok {
		t.Fatal("snell outbound not registered")
	}
}

func TestSnellV6LoopbackEcho(t *testing.T) {
	psk := "test-snell-v6-psk-123456"
	svc, err := snellv6.NewService(snellv6.ServerOptions{
		PSK:     []byte(psk),
		Handler: echoSnellHandler{},
	})
	if err != nil {
		t.Fatalf("snellv6.NewService: %v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				_ = svc.NewConnection(context.Background(), conn, M.SocksaddrFromNet(conn.RemoteAddr()), nil)
			}(c)
		}
	}()

	addr := ln.Addr().(*net.TCPAddr)
	ob, err := newOutboundWithDialer(nil, "snell-v6-test", stdDialer{}, Options{
		ServerOptions: option.ServerOptions{
			Server:     "127.0.0.1",
			ServerPort: uint16(addr.Port),
		},
		PSK:     psk,
		Version: 6,
		Mode:    "default",
	})
	if err != nil {
		t.Fatalf("newOutboundWithDialer: %v", err)
	}
	defer ob.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, err := ob.DialContext(ctx, N.NetworkTCP, M.ParseSocksaddrHostPort("example.com", 80))
	if err != nil {
		t.Fatalf("DialContext v6: %v", err)
	}
	defer c.Close()

	msg := "hello snell v6 native!"
	if _, err := c.Write([]byte(msg)); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, len(msg))
	if _, err := io.ReadFull(c, buf); err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(buf) != msg {
		t.Fatalf("echo mismatch: got %q want %q", string(buf), msg)
	}
}

func TestSnellV4LoopbackEcho(t *testing.T) {
	psk := "test-snell-v4-psk-123456"
	svc, err := snellv5.NewService(snellv5.ServiceOptions{
		PSK:     []byte(psk),
		Handler: echoSnellHandler{},
	})
	if err != nil {
		t.Fatalf("snellv4.NewService: %v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				_ = svc.NewConnection(context.Background(), conn, M.SocksaddrFromNet(conn.RemoteAddr()), nil)
			}(c)
		}
	}()

	addr := ln.Addr().(*net.TCPAddr)
	ob, err := newOutboundWithDialer(nil, "snell-v4-test", stdDialer{}, Options{
		ServerOptions: option.ServerOptions{
			Server:     "127.0.0.1",
			ServerPort: uint16(addr.Port),
		},
		PSK:     psk,
		Version: 4,
	})
	if err != nil {
		t.Fatalf("newOutboundWithDialer: %v", err)
	}
	defer ob.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, err := ob.DialContext(ctx, N.NetworkTCP, M.ParseSocksaddrHostPort("example.com", 443))
	if err != nil {
		t.Fatalf("DialContext v4: %v", err)
	}
	defer c.Close()

	msg := "hello snell v4/v5 native!"
	if _, err := c.Write([]byte(msg)); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, len(msg))
	if _, err := io.ReadFull(c, buf); err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(buf) != msg {
		t.Fatalf("echo mismatch: got %q want %q", string(buf), msg)
	}
}
