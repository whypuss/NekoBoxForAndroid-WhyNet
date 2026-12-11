package whynet

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/option"
)

func TestFrameAndReorder(t *testing.T) {
	f := &Frame{
		Version:  Version1,
		Type:     TypeData,
		Flags:    FlagDup,
		StreamID: 7,
		Seq:      42,
		Payload:  []byte("hello-whynet-nb4a"),
	}
	var buf bytes.Buffer
	if err := WriteFrame(&buf, f); err != nil {
		t.Fatalf("WriteFrame: %v", err)
	}
	got, err := ReadFrame(&buf)
	if err != nil {
		t.Fatalf("ReadFrame: %v", err)
	}
	if got.StreamID != f.StreamID || got.Seq != f.Seq || !bytes.Equal(got.Payload, f.Payload) {
		t.Fatalf("frame mismatch: got=%+v want=%+v", got, f)
	}

	rb := NewReorderBuffer()
	if err := rb.Push(2, []byte("world")); err != nil {
		t.Fatalf("Push(2): %v", err)
	}
	if err := rb.Push(1, []byte("hello ")); err != nil {
		t.Fatalf("Push(1): %v", err)
	}
	if err := rb.Push(2, []byte("world")); err != nil {
		t.Fatalf("duplicate Push(2): %v", err)
	}
	rb.PushFin(3)

	all, err := io.ReadAll(rb)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if string(all) != "hello world" {
		t.Fatalf("unexpected reordered output: %q", string(all))
	}
}

func TestOutboundRegistration(t *testing.T) {
	reg := outbound.NewRegistry()
	RegisterOutbound(reg)

	rawOpts, ok := reg.CreateOptions(Type)
	if !ok {
		t.Fatal("whynet outbound type not registered")
	}
	opts, ok := rawOpts.(*Options)
	if !ok {
		t.Fatalf("unexpected options type: %T", rawOpts)
	}
	opts.ServerOptions = option.ServerOptions{Server: "127.0.0.1", ServerPort: 8443}
	opts.Token = "test-token"
	opts.Mode = "hybrid"
	opts.Insecure = true

	ob, err := reg.CreateOutbound(context.Background(), nil, nil, "whynet-out", Type, opts)
	if err != nil {
		t.Fatalf("CreateOutbound: %v", err)
	}
	if ob.Type() != Type || ob.Tag() != "whynet-out" {
		t.Fatalf("unexpected outbound metadata: type=%s tag=%s", ob.Type(), ob.Tag())
	}
}
