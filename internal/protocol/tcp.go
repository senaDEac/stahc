package protocol

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"time"

	pb "stahc/internal/protocol/pb"
)

// Frame TCP: [4 bytes length BE][Envelope protobuf].
// Usado sobre o túnel WireGuard — a criptografia já vem do WG.

const (
	maxFrame    = 1 << 20 // 1 MiB por mensagem
	protoVer    = 1
	dialTimeout = 5 * time.Second
)

// Listen abre um listener TCP no endereço do túnel (ex.: "[fd00:57ac::1]:7777").
func Listen(addr string) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen %s: %w", addr, err)
	}
	return ln, nil
}

// AcceptLoop aceita conexões e entrega envelopes decodificados via channel.
// Cada conexão pode enviar múltiplos envelopes.
func AcceptLoop(ln net.Listener) <-chan *Conn {
	out := make(chan *Conn, 16)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				close(out)
				return
			}
			out <- &Conn{c: c, Reader: newFrameReader(c), Writer: newFrameWriter(c)}
		}
	}()
	return out
}

// Dial conecta a um peer do túnel.
func Dial(addr string) (*Conn, error) {
	c, err := net.DialTimeout("tcp", addr, dialTimeout)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}
	return &Conn{c: c, Reader: newFrameReader(c), Writer: newFrameWriter(c)}, nil
}

// Conn é uma conexão TCP multiplexada de envelopes.
type Conn struct {
	c      net.Conn
	Reader *frameReader
	Writer *frameWriter
}

// Send serializa e envia um envelope.
func (c *Conn) Send(env *pb.Envelope) error {
	return c.Writer.send(env)
}

// Recv lê o próximo envelope.
func (c *Conn) Recv() (*pb.Envelope, error) {
	return c.Reader.recv()
}

// SendChat envia uma mensagem de chat 1:1.
func (c *Conn) SendChat(de, para, texto string) error {
	env, err := NewEnvelope(pb.MessageType_MSG_1TO1, protoVer, &pb.ChatMessage{
		De: de, Para: para, Texto: texto, Ts: time.Now().UnixMilli(),
	}, NewMsgID())
	if err != nil {
		return err
	}
	return c.Send(env)
}

// Close encerra a conexão.
func (c *Conn) Close() error { return c.c.Close() }

// Addr retorna o endereço remoto.
func (c *Conn) Addr() net.Addr { return c.c.RemoteAddr() }

type frameReader struct{ r io.Reader }
type frameWriter struct{ w io.Writer }

func newFrameReader(r io.Reader) *frameReader  { return &frameReader{r: r} }
func newFrameWriter(w io.Writer) *frameWriter  { return &frameWriter{w: w} }

func (fr *frameReader) recv() (*pb.Envelope, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(fr.r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 || n > maxFrame {
		return nil, fmt.Errorf("frame inválido: %d bytes", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(fr.r, buf); err != nil {
		return nil, err
	}
	return Unmarshal(buf)
}

func (fw *frameWriter) send(env *pb.Envelope) error {
	raw, err := Marshal(env)
	if err != nil {
		return err
	}
	if len(raw) > maxFrame {
		return fmt.Errorf("mensagem muito grande: %d bytes", len(raw))
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(raw)))
	if _, err := fw.w.Write(hdr[:]); err != nil {
		return err
	}
	_, err = fw.w.Write(raw)
	return err
}

// NewMsgID gera uuid para deduplicação (mesmo esquema do invite).
func NewMsgID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
