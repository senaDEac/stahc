// Package handshake implementa o resgate Noise XX (docs/protocolo.md §2).
//
// XX:  -> e ; <- e, ee, s, es ; -> s, se
// O iniciador (novo membro) autentica o respondedor (bootstrap) via
// chave estática DH25519 pinada — distribuída no convite-pacote.
package handshake

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/flynn/noise"
	"golang.org/x/crypto/curve25519"
)

var Suite = noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256)

// DHKey é o par de chaves Diffie-Hellman do handshake.
type DHKey = noise.DHKey

// Prologue identifica o protocolo — ambos os lados devem usar o mesmo.
var Prologue = []byte("stahc-redeem-v1")

// Session é um canal criptografado pós-handshake Noise XX.
type Session struct {
	conn     net.Conn
	send, recv *noise.CipherState
}

// GenKey gera um par DH25519 para o handshake.
func GenKey() (noise.DHKey, error) {
	return Suite.GenerateKeypair(rand.Reader)
}

// KeyFromBytes converte 32 bytes em DHKey (para chave estática pinada).
func KeyFromBytes(pub []byte) noise.DHKey {
	return noise.DHKey{Public: append([]byte(nil), pub...)}
}

// PubFromPriv deriva a chave pública DH25519 a partir da privada
// (X25519 com o basepoint) — usado para restaurar estado persistido.
func PubFromPriv(priv []byte) ([]byte, error) {
	if len(priv) != 32 {
		return nil, errors.New("chave privada DH25519 inválida")
	}
	var basepoint [32]byte
	basepoint[0] = 9
	pub, err := curve25519.X25519(priv, basepoint[:])
	if err != nil {
		return nil, err
	}
	return pub, nil
}

// InitiatorHandshake executa Noise XX como iniciador.
// static: par de chaves DH25519 do iniciador (pode ser efêmero).
// Retorna a sessão e a chave estática pública do respondedor (para
// o chamador verificar contra a chave pinada do convite).
func InitiatorHandshake(conn net.Conn, static noise.DHKey, payload []byte) (*Session, []byte, error) {
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:   Suite,
		Random:        rand.Reader,
		Pattern:       noise.HandshakeXX,
		Initiator:     true,
		Prologue:      Prologue,
		StaticKeypair: static,
	})
	if err != nil {
		return nil, nil, err
	}

	// -> e
	m, _, _, err := hs.WriteMessage(nil, nil)
	if err != nil {
		return nil, nil, err
	}
	if err := writeHMsg(conn, m); err != nil {
		return nil, nil, err
	}

	// <- e, ee, s, es
	raw, err := readHMsg(conn)
	if err != nil {
		return nil, nil, err
	}
	if _, _, _, err := hs.ReadMessage(nil, raw); err != nil {
		return nil, nil, fmt.Errorf("handshake msg2: %w", err)
	}

	// -> s, se  (payload viaja criptografado dentro da mensagem)
	m, cs1, cs2, err := hs.WriteMessage(nil, payload)
	if err != nil {
		return nil, nil, err
	}
	if err := writeHMsg(conn, m); err != nil {
		return nil, nil, err
	}
	if cs1 == nil || cs2 == nil {
		return nil, nil, errors.New("handshake incompleto")
	}
	return &Session{conn: conn, send: cs1, recv: cs2}, hs.PeerStatic(), nil
}

// ResponderHandshake executa Noise XX como respondedor (bootstrap).
func ResponderHandshake(conn net.Conn, static noise.DHKey) (*Session, []byte, []byte, error) {
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:   Suite,
		Random:        rand.Reader,
		Pattern:       noise.HandshakeXX,
		Initiator:     false,
		Prologue:      Prologue,
		StaticKeypair: static,
	})
	if err != nil {
		return nil, nil, nil, err
	}

	// <- e
	raw, err := readHMsg(conn)
	if err != nil {
		return nil, nil, nil, err
	}
	if _, _, _, err := hs.ReadMessage(nil, raw); err != nil {
		return nil, nil, nil, fmt.Errorf("handshake msg1: %w", err)
	}

	// -> e, ee, s, es
	m, _, _, err := hs.WriteMessage(nil, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := writeHMsg(conn, m); err != nil {
		return nil, nil, nil, err
	}

	// <- s, se (payload = RedeemRequest)
	raw, err = readHMsg(conn)
	if err != nil {
		return nil, nil, nil, err
	}
	payload, cs1, cs2, err := hs.ReadMessage(nil, raw)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("handshake msg3: %w", err)
	}
	if cs1 == nil || cs2 == nil {
		return nil, nil, nil, errors.New("handshake incompleto")
	}
	// respondedor envia com cs2, recebe com cs1
	return &Session{conn: conn, send: cs2, recv: cs1}, hs.PeerStatic(), payload, nil
}

// Send criptografa e envia um payload no canal.
func (s *Session) Send(payload []byte) error {
	ct, err := s.send.Encrypt(nil, nil, payload)
	if err != nil {
		return err
	}
	return writeTMsg(s.conn, ct)
}

// Recv descriptografa o próximo payload.
func (s *Session) Recv() ([]byte, error) {
	ct, err := readTMsg(s.conn)
	if err != nil {
		return nil, err
	}
	return s.recv.Decrypt(nil, nil, ct)
}

// Close encerra a sessão.
func (s *Session) Close() error { return s.conn.Close() }

// --- framing ---
// handshake: uint16 BE | transport: uint32 BE (limite 1 MiB)

func writeHMsg(w io.Writer, b []byte) error {
	if len(b) > 65535 {
		return errors.New("msg handshake grande demais")
	}
	var hdr [2]byte
	binary.BigEndian.PutUint16(hdr[:], uint16(len(b)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(b)
	return err
}

func readHMsg(r io.Reader) ([]byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(hdr[:]))
	buf := make([]byte, n)
	_, err := io.ReadFull(r, buf)
	return buf, err
}

func writeTMsg(w io.Writer, b []byte) error {
	if len(b) > 1<<20 {
		return errors.New("msg transporte grande demais")
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(b)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(b)
	return err
}

func readTMsg(r io.Reader) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 || n > 1<<20 {
		return nil, fmt.Errorf("frame inválido: %d", n)
	}
	buf := make([]byte, n)
	_, err := io.ReadFull(r, buf)
	return buf, err
}

// DialTCP conecta com timeout.
func DialTCP(addr string) (net.Conn, error) {
	return net.DialTimeout("tcp", addr, 5*time.Second)
}
