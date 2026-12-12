package snell

import (
	"context"
	"errors"
	"net"
	"strings"

	snellproto "libcore/snell/protocol"
	"libcore/snell/protocol/snellv4"
	"libcore/snell/protocol/snellv6"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/dialer"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/bufio"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/logger"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

const Type = "snell"

type Options struct {
	option.DialerOptions
	option.ServerOptions
	PSK      string `json:"psk"`
	UserKey  string `json:"user_key,omitempty"`
	Version  int    `json:"version,omitempty"`
	Reuse    *bool  `json:"reuse,omitempty"`
	ObfsMode string `json:"obfs_mode,omitempty"`
	ObfsHost string `json:"obfs_host,omitempty"`
	Mode     string `json:"mode,omitempty"` // Snell v6 mode: default, unshaped, unsafe-raw
}

func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[Options](registry, Type, NewOutbound)
}

type snellClient interface {
	snellproto.Method
	DialContext(ctx context.Context, destination M.Socksaddr) (net.Conn, error)
	Reset()
	Close() error
}

var _ adapter.InterfaceUpdateListener = (*Outbound)(nil)

type Outbound struct {
	outbound.Adapter
	logger     logger.ContextLogger
	dialer     N.Dialer
	client     snellClient
	serverAddr M.Socksaddr
	reuse      bool
}

func NewOutbound(ctx context.Context, _ adapter.Router, logger log.ContextLogger, tag string, opts Options) (adapter.Outbound, error) {
	if opts.Server == "" || opts.ServerPort == 0 {
		return nil, errors.New("snell outbound requires server and server_port")
	}
	if opts.PSK == "" && opts.UserKey == "" {
		return nil, errors.New("snell outbound requires psk")
	}
	outboundDialer, err := dialer.New(ctx, opts.DialerOptions, opts.ServerIsDomain())
	if err != nil {
		return nil, err
	}
	return newOutboundWithDialer(logger, tag, outboundDialer, opts)
}

func newOutboundWithDialer(logger logger.ContextLogger, tag string, outboundDialer N.Dialer, opts Options) (*Outbound, error) {
	serverAddr := opts.ServerOptions.Build()
	version := opts.Version
	if version == 0 {
		version = 4
	}
	reuse := true
	if opts.Reuse != nil {
		reuse = *opts.Reuse
	}

	var client snellClient
	var err error
	switch version {
	case 4, 5:
		obfsStr := strings.ToLower(strings.TrimSpace(opts.ObfsMode))
		if obfsStr == "none" || obfsStr == "off" {
			obfsStr = ""
		}
		var obfsMode snellproto.ObfsMode
		obfsMode, err = snellproto.ParseObfsMode(obfsStr)
		if err != nil {
			return nil, err
		}
		client, err = snellv4.NewClient(snellv4.ClientOptions{
			PSK:      []byte(opts.PSK),
			UserKey:  []byte(opts.UserKey),
			Reuse:    reuse,
			ObfsMode: obfsMode,
			ObfsHost: opts.ObfsHost,
			Dialer:   outboundDialer,
			Server:   serverAddr,
		})
	case 6:
		modeStr := strings.ToLower(strings.TrimSpace(opts.Mode))
		var mode snellv6.Mode
		mode, err = snellv6.ParseMode(modeStr)
		if err != nil {
			return nil, err
		}
		client, err = snellv6.NewClient(snellv6.ClientOptions{
			PSK:     []byte(opts.PSK),
			UserKey: []byte(opts.UserKey),
			Mode:    mode,
			Reuse:   reuse,
			Dialer:  outboundDialer,
			Server:  serverAddr,
		})
	default:
		return nil, E.New("snell: unsupported version ", version)
	}
	if err != nil {
		return nil, err
	}

	return &Outbound{
		Adapter:    outbound.NewAdapterWithDialerOptions(Type, tag, []string{N.NetworkTCP, N.NetworkUDP}, opts.DialerOptions),
		logger:     logger,
		dialer:     outboundDialer,
		client:     client,
		serverAddr: serverAddr,
		reuse:      reuse,
	}, nil
}

func (h *Outbound) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	switch N.NetworkName(network) {
	case N.NetworkTCP:
		if h.logger != nil {
			h.logger.InfoContext(ctx, "snell outbound connection to ", destination)
		}
		return h.client.DialContext(ctx, destination)
	case N.NetworkUDP:
		if h.logger != nil {
			h.logger.InfoContext(ctx, "snell outbound packet connection to ", destination)
		}
		conn, err := h.dialer.DialContext(ctx, N.NetworkTCP, h.serverAddr)
		if err != nil {
			return nil, err
		}
		packetConn, err := h.client.DialPacketConn(conn)
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		return bufio.NewBindPacketConn(packetConn, destination), nil
	default:
		return nil, E.Extend(N.ErrUnknownNetwork, network)
	}
}

func (h *Outbound) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	if h.logger != nil {
		h.logger.InfoContext(ctx, "snell outbound packet connection to ", destination)
	}
	conn, err := h.dialer.DialContext(ctx, N.NetworkTCP, h.serverAddr)
	if err != nil {
		return nil, err
	}
	packetConn, err := h.client.DialPacketConn(conn)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return packetConn, nil
}

func (h *Outbound) InterfaceUpdated() {
	h.client.Reset()
}

func (h *Outbound) Close() error {
	return h.client.Close()
}
