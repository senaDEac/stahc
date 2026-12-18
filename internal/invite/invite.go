// Package invite implementa emissão, serialização e validação de convites
// de uso único (docs/protocolo.md §2.2 e relatorio §3.1).
//
// Formato no fio: "stahc-invite1." + base64url(protobuf Invite).
package invite

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"

	"stahc/internal/crypto"
	pb "stahc/internal/protocol/pb"
)

const prefix = "stahc-invite1."

// Create gera um convite assinado pela identidade emissora.
// endpoints: lista "IP:porta" de bootstrap nodes conhecidos do emissor.
func Create(id *crypto.Identity, endpoints []string, ttl time.Duration) (string, *pb.Invite, error) {
	cred := make([]byte, 32)
	if _, err := rand.Read(cred); err != nil {
		return "", nil, err
	}
	inv := &pb.Invite{
		IdConvite:     newUUID(),
		Endpoints:     endpoints,
		Credencial:    base64.RawURLEncoding.EncodeToString(cred),
		ExpiraEm:      time.Now().Add(ttl).Unix(),
		EmissorPubkey: id.PublicKeyB64(),
	}

	payload, err := proto.Marshal(inv) // assinatura ainda vazia = payload canônico
	if err != nil {
		return "", nil, err
	}
	inv.Assinatura = base64.RawURLEncoding.EncodeToString(id.Sign(payload))

	raw, err := proto.Marshal(inv)
	if err != nil {
		return "", nil, err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(raw), inv, nil
}

// Parse decodifica e valida a assinatura de um convite serializado.
// Não verifica uso/expiração — isso é responsabilidade do bootstrap node.
func Parse(s string) (*pb.Invite, error) {
	if len(s) <= len(prefix) || s[:len(prefix)] != prefix {
		return nil, errors.New("formato de convite inválido (prefixo)")
	}
	raw, err := base64.RawURLEncoding.DecodeString(s[len(prefix):])
	if err != nil {
		return nil, fmt.Errorf("convite mal codificado: %w", err)
	}
	inv := &pb.Invite{}
	if err := proto.Unmarshal(raw, inv); err != nil {
		return nil, fmt.Errorf("convite mal formado: %w", err)
	}
	if inv.IdConvite == "" || inv.Credencial == "" || len(inv.Endpoints) == 0 {
		return nil, errors.New("convite incompleto")
	}

	// Verifica assinatura sobre o payload sem o campo assinatura.
	payload, err := proto.Marshal(&pb.Invite{
		IdConvite:     inv.IdConvite,
		Endpoints:     inv.Endpoints,
		Credencial:    inv.Credencial,
		ExpiraEm:      inv.ExpiraEm,
		EmissorPubkey: inv.EmissorPubkey,
	})
	if err != nil {
		return nil, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(inv.Assinatura)
	if err != nil {
		return nil, fmt.Errorf("assinatura mal codificada: %w", err)
	}
	if err := crypto.Verify(inv.EmissorPubkey, payload, sig); err != nil {
		return nil, err
	}
	return inv, nil
}

// Expired reporta se o convite já expirou.
func Expired(inv *pb.Invite) bool {
	return time.Now().Unix() > inv.ExpiraEm
}

// newUUID gera um uuid v4 simples (sem dependência externa).
func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
