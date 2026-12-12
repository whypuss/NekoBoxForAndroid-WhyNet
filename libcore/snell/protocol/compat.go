package snell

import (
	"github.com/sagernet/sing/common/buf"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

type EarlyReader interface {
	NeedHandshakeForRead() bool
}

type EarlyWriter interface {
	NeedHandshakeForWrite() bool
}

type PacketBatchWriter interface {
	WritePacketBatch(buffers []*buf.Buffer, destinations []M.Socksaddr) error
}

type PacketBatchWriteCreator interface {
	CreatePacketBatchWriter() (PacketBatchWriter, bool)
}

func NewBufferSize(o N.ReadWaitOptions, bufferSize int) *buf.Buffer {
	bufferSize += o.FrontHeadroom + o.RearHeadroom
	buffer := buf.NewSize(bufferSize)
	if o.FrontHeadroom > 0 {
		buffer.Resize(o.FrontHeadroom, 0)
	}
	return buffer
}
