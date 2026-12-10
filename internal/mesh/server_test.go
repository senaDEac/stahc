package mesh

import (
	"encoding/base64"
	"testing"

	"stahc/internal/crypto"
	"stahc/internal/protocol/pb"
)

func signedNotice(t *testing.T, id *crypto.Identity) *pb.UpdateNotice {
	t.Helper()
	u := &pb.UpdateNotice{Versao: "9.9.9", AssetHash: "abc", Ts: 12345, Ttl: 4}
	u.ReleasePub = id.PublicKeyB64()
	u.Assinatura = base64.RawURLEncoding.EncodeToString(id.Sign(updatePayload(u)))
	return u
}

func TestVerifyUpdateSemPolitica(t *testing.T) {
	s := &Server{}
	if !s.verifyUpdate(&pb.UpdateNotice{Versao: "1.0.0"}) {
		t.Fatal("sem releasePub configurada deveria aceitar")
	}
}

func TestVerifyUpdateAssinaturaValida(t *testing.T) {
	id, err := crypto.Generate()
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{releasePub: id.PublicKeyB64()}
	if !s.verifyUpdate(signedNotice(t, id)) {
		t.Fatal("notice assinado pela chave confiável deveria passar")
	}
}

func TestVerifyUpdateChaveErrada(t *testing.T) {
	confiavel, _ := crypto.Generate()
	atacante, _ := crypto.Generate()
	s := &Server{releasePub: confiavel.PublicKeyB64()}
	if s.verifyUpdate(signedNotice(t, atacante)) {
		t.Fatal("notice assinado por chave divergente deveria falhar")
	}
}

func TestVerifyUpdateSemAssinatura(t *testing.T) {
	id, _ := crypto.Generate()
	s := &Server{releasePub: id.PublicKeyB64()}
	u := signedNotice(t, id)
	u.Assinatura = ""
	if s.verifyUpdate(u) {
		t.Fatal("notice sem assinatura deveria falhar com política ativa")
	}
}

func TestContiguousAsset(t *testing.T) {
	full := make([]byte, assetChunk)
	chunks := map[uint64][]byte{
		0:              full,
		assetChunk:     full,
		2 * assetChunk: []byte{1, 2, 3}, // último parcial — termina aqui
		3 * assetChunk: full,            // depois do parcial — não alcançado
	}
	if got := contiguousAsset(chunks); got != 2*assetChunk+3 {
		t.Fatalf("contíguo = %d, esperado %d", got, 2*assetChunk+3)
	}
	if got := contiguousAsset(map[uint64][]byte{}); got != 0 {
		t.Fatalf("vazio = %d, esperado 0", got)
	}
}

func TestVerifyUpdatePayloadAlterado(t *testing.T) {
	id, _ := crypto.Generate()
	s := &Server{releasePub: id.PublicKeyB64()}
	u := signedNotice(t, id)
	u.AssetHash = "outro" // adultera após assinar
	if s.verifyUpdate(u) {
		t.Fatal("payload adulterado deveria falhar")
	}
}
