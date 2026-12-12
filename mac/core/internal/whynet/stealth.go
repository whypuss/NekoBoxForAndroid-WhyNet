package whynet

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	utls "github.com/metacubex/utls"
	"github.com/sagernet/sing/common"
)

const (
	StealthUDPHeaderSize    = 19
	MaxStealthUDPPacketSize = 1350
)

func deriveTCPGateKey(token string) [32]byte {
	return sha256.Sum256([]byte("whynet-v2-tcp-gate:" + token))
}

func computeTCPGateTag(key []byte, nonce []byte, bucket int64) [16]byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(nonce)
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(bucket))
	mac.Write(b[:])
	sum := mac.Sum(nil)
	var out [16]byte
	copy(out[:], sum[:16])
	return out
}

// MakeStealthSessionID creates a 32-byte TLS 1.3 legacy_session_id indistinguishable
// from uniform random bytes while authenticating to the WhyNet v2 TCP Stealth Gate.
func MakeStealthSessionID(token string, now time.Time) ([32]byte, error) {
	var sid [32]byte
	if _, err := io.ReadFull(rand.Reader, sid[:16]); err != nil {
		return sid, err
	}
	key := deriveTCPGateKey(token)
	tag := computeTCPGateTag(key[:], sid[:16], CurrentAuthBucket(now))
	copy(sid[16:32], tag[:])
	return sid, nil
}

// DialWhyTLS performs a WhyTLS Chrome uTLS TLS 1.3 handshake over rawConn:
//   - Zero-SNI by default (omits SNI extension when sni is empty/IP/localhost)
//   - Embeds the hidden 32-byte anti-replay SessionID HMAC for the Ghost Gate
//   - ZERO custom ALPN strings ("h2", "http/1.1" only)
func DialWhyTLS(ctx context.Context, rawConn net.Conn, sni, token string, insecure bool, pinSHA256 string) (net.Conn, error) {
	cleanSNI := strings.TrimSpace(sni)
	if cleanSNI == "" || strings.EqualFold(cleanSNI, "localhost") || net.ParseIP(cleanSNI) != nil {
		cleanSNI = ""
	}
	cleanPin := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(pinSHA256), ":", ""))
	uCfg := &utls.Config{
		ServerName: cleanSNI,
		MinVersion: utls.VersionTLS13,
	}
	if cleanPin != "" {
		uCfg.InsecureSkipVerify = true
		uCfg.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("peer presented no certificate")
			}
			sum := sha256.Sum256(rawCerts[0])
			got := hex.EncodeToString(sum[:])
			if got != cleanPin {
				return fmt.Errorf("whynet pinSHA256 mismatch: got %s, want %s", got, cleanPin)
			}
			return nil
		}
	} else if insecure || cleanSNI == "" {
		uCfg.InsecureSkipVerify = true
	}

	uconn := utls.UClient(rawConn, uCfg, utls.HelloChrome_Auto)
	if err := uconn.BuildHandshakeState(); err != nil {
		return nil, fmt.Errorf("whytls build state: %w", err)
	}
	sid, err := MakeStealthSessionID(token, time.Now())
	if err != nil {
		return nil, fmt.Errorf("whytls sid: %w", err)
	}
	uconn.HandshakeState.Hello.SessionId = sid[:]
	if err := uconn.MarshalClientHello(); err != nil {
		return nil, fmt.Errorf("whytls marshal hello: %w", err)
	}
	if err := uconn.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	return uconn, nil
}

type WhyTLSPadProfile struct {
	StopFrames uint32
	MinPad     int
	MaxPad     int
	SplitFirst bool
	ChaffProb  int
}

func NewWhyTLSPadProfile(token string, sessionID [SessionIDSize]byte) WhyTLSPadProfile {
	h := sha256.New()
	h.Write([]byte("whytls-pad-curve:"))
	h.Write([]byte(token))
	h.Write([]byte(":"))
	h.Write(sessionID[:])
	seed := h.Sum(nil)

	minPad := 48 + int(seed[1]%80)
	maxPad := minPad + 160 + int(seed[2]%240)
	return WhyTLSPadProfile{
		StopFrames: uint32(6 + int(seed[0]%5)),
		MinPad:     minPad,
		MaxPad:     maxPad,
		SplitFirst: (seed[3] & 1) == 1,
		ChaffProb:  15 + int(seed[4]%26),
	}
}

var udpBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 4096)
		return &b
	},
}

// StealthPacketConn wraps a net.PacketConn with WhyNet v2 QUIC-1RTT header masking,
// full Long-Header Initial masking + length randomization, and fast 8-byte per-packet MAC.
type StealthPacketConn struct {
	net.PacketConn
	key        [32]byte
	bootPrefix [4]byte
	bootMask   [8]byte
	saltSeq    atomic.Uint32
}

func NewStealthPacketConn(base net.PacketConn, token string) *StealthPacketConn {
	s := &StealthPacketConn{
		PacketConn: base,
		key:        sha256.Sum256([]byte("whynet-v2-udp-v1:" + token)),
	}
	_, _ = io.ReadFull(rand.Reader, s.bootPrefix[:])
	_, _ = io.ReadFull(rand.Reader, s.bootMask[:])
	return s
}

func (s *StealthPacketConn) SetReadBuffer(bytes int) error {
	if c, ok := common.Cast[interface{ SetReadBuffer(int) error }](s.PacketConn); ok {
		return c.SetReadBuffer(bytes)
	}
	return nil
}

func (s *StealthPacketConn) SetWriteBuffer(bytes int) error {
	if c, ok := common.Cast[interface{ SetWriteBuffer(int) error }](s.PacketConn); ok {
		return c.SetWriteBuffer(bytes)
	}
	return nil
}

func (s *StealthPacketConn) nextSalt() [8]byte {
	var salt [8]byte
	copy(salt[0:4], s.bootPrefix[:])
	binary.BigEndian.PutUint32(salt[4:8], s.saltSeq.Add(1))
	for i := 0; i < 8; i++ {
		salt[i] ^= s.bootMask[i]
	}
	return salt
}

func (s *StealthPacketConn) keystreamBlock(salt [8]byte, blockIdx uint32) [32]byte {
	var in [32 + 8 + 4]byte
	copy(in[0:32], s.key[:])
	copy(in[32:40], salt[:])
	binary.BigEndian.PutUint32(in[40:44], blockIdx)
	return sha256.Sum256(in[:])
}

func (s *StealthPacketConn) computePacketTag(hdrByte byte, salt [8]byte, encLen uint16, maskedHead []byte, totalLen int) [8]byte {
	var in [32 + 14 + 48]byte
	copy(in[0:32], s.key[:])
	in[32] = 'M'
	in[33] = hdrByte
	copy(in[34:42], salt[:])
	binary.BigEndian.PutUint16(in[42:44], encLen)
	binary.BigEndian.PutUint16(in[44:46], uint16(totalLen))
	headLen := len(maskedHead)
	if headLen > 48 {
		headLen = 48
	}
	copy(in[46:46+headLen], maskedHead[:headLen])
	sum := sha256.Sum256(in[:46+headLen])
	var tag [8]byte
	copy(tag[:], sum[:8])
	return tag
}

func (s *StealthPacketConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(p) > 65000 {
		return 0, fmt.Errorf("whynet stealth udp packet too large: %d", len(p))
	}

	salt := s.nextSalt()
	isLongHeader := (p[0] & 0x80) != 0

	padLen := 0
	if isLongHeader {
		maxPad := MaxStealthUDPPacketSize - StealthUDPHeaderSize - len(p)
		if maxPad > 64 {
			maxPad = 64
		}
		if maxPad >= 16 {
			padLen = 16 + int(salt[1])%(maxPad-15)
		} else if maxPad > 0 {
			padLen = maxPad
		}
	}

	totalLen := StealthUDPHeaderSize + len(p) + padLen
	var bufPtr *[]byte
	var out []byte
	if totalLen <= 4096 {
		bufPtr = udpBufPool.Get().(*[]byte)
		out = (*bufPtr)[:totalLen]
	} else {
		out = make([]byte, totalLen)
	}

	hdrByte := byte(0x40 | (salt[0] & 0x3F))
	out[0] = hdrByte
	copy(out[1:9], salt[:])

	ks0 := s.keystreamBlock(salt, 0)
	encLen := uint16(len(p)) ^ binary.BigEndian.Uint16(ks0[0:2])
	binary.BigEndian.PutUint16(out[17:19], encLen)

	dstPayload := out[StealthUDPHeaderSize : StealthUDPHeaderSize+len(p)]
	copy(dstPayload, p)

	if isLongHeader {
		n := len(dstPayload)
		first := 30
		if first > n {
			first = n
		}
		for i := 0; i < first; i++ {
			dstPayload[i] ^= ks0[2+i]
		}
		off := first
		var blk uint32 = 1
		for off < n {
			ks := s.keystreamBlock(salt, blk)
			blk++
			lim := off + 32
			if lim > n {
				lim = n
			}
			for i := off; i < lim; i++ {
				dstPayload[i] ^= ks[i-off]
			}
			off = lim
		}
		padDst := out[StealthUDPHeaderSize+len(p):]
		poff := 0
		for poff < len(padDst) {
			ks := s.keystreamBlock(salt, blk)
			blk++
			copied := copy(padDst[poff:], ks[:])
			poff += copied
		}
	} else {
		lim := 30
		if lim > len(dstPayload) {
			lim = len(dstPayload)
		}
		for i := 0; i < lim; i++ {
			dstPayload[i] ^= ks0[2+i]
		}
	}

	tag := s.computePacketTag(hdrByte, salt, encLen, dstPayload, totalLen)
	copy(out[9:17], tag[:])

	_, err := s.PacketConn.WriteTo(out, addr)
	if bufPtr != nil {
		udpBufPool.Put(bufPtr)
	}
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

func (s *StealthPacketConn) ReadFrom(p []byte) (int, net.Addr, error) {
	bufPtr := udpBufPool.Get().(*[]byte)
	defer udpBufPool.Put(bufPtr)
	raw := *bufPtr

	for {
		n, addr, err := s.PacketConn.ReadFrom(raw)
		if err != nil {
			return 0, addr, err
		}
		if n < StealthUDPHeaderSize+1 {
			continue
		}

		hdrByte := raw[0]
		var salt [8]byte
		copy(salt[:], raw[1:9])
		gotTag := raw[9:17]
		encLen := binary.BigEndian.Uint16(raw[17:19])

		ks0 := s.keystreamBlock(salt, 0)
		origLen := int(encLen ^ binary.BigEndian.Uint16(ks0[0:2]))
		if origLen <= 0 || StealthUDPHeaderSize+origLen > n {
			continue
		}

		maskedPayload := raw[StealthUDPHeaderSize : StealthUDPHeaderSize+origLen]
		expTag := s.computePacketTag(hdrByte, salt, encLen, maskedPayload, n)
		if subtle.ConstantTimeCompare(gotTag, expTag[:]) != 1 {
			continue
		}

		firstByte := maskedPayload[0] ^ ks0[2]
		isLongHeader := (firstByte & 0x80) != 0

		if origLen > len(p) {
			origLen = len(p)
		}
		copy(p[:origLen], maskedPayload[:origLen])

		if isLongHeader {
			first := 30
			if first > origLen {
				first = origLen
			}
			for i := 0; i < first; i++ {
				p[i] ^= ks0[2+i]
			}
			off := first
			var blk uint32 = 1
			for off < origLen {
				ks := s.keystreamBlock(salt, blk)
				blk++
				lim := off + 32
				if lim > origLen {
					lim = origLen
				}
				for i := off; i < lim; i++ {
					p[i] ^= ks[i-off]
				}
				off = lim
			}
		} else {
			lim := 30
			if lim > origLen {
				lim = origLen
			}
			for i := 0; i < lim; i++ {
				p[i] ^= ks0[2+i]
			}
		}

		return origLen, addr, nil
	}
}

func RandIntn(max int) int {
	if max <= 1 {
		return 0
	}
	var b [2]byte
	_, _ = rand.Read(b[:])
	return int(binary.BigEndian.Uint16(b[:])) % max
}

func RandHex(numBytes int) string {
	if numBytes <= 0 {
		return ""
	}
	b := make([]byte, numBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func WrapPaddedPayload(data []byte, padLen int) []byte {
	if padLen <= 0 {
		return data
	}
	if padLen > 4096 {
		padLen = 4096
	}
	out := make([]byte, 2+len(data)+padLen)
	binary.BigEndian.PutUint16(out[0:2], uint16(padLen))
	copy(out[2:2+len(data)], data)
	_, _ = rand.Read(out[2+len(data):])
	return out
}

func UnwrapPaddedPayload(b []byte) ([]byte, error) {
	if len(b) < 2 {
		return nil, errors.New("padded payload too short")
	}
	padLen := int(binary.BigEndian.Uint16(b[0:2]))
	if 2+padLen > len(b) {
		return nil, fmt.Errorf("invalid padLen %d for payload len %d", padLen, len(b))
	}
	return b[2 : len(b)-padLen], nil
}
