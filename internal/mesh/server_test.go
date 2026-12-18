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

func TestChatMsgAssinatura(t *testing.T) {
	id, _ := crypto.Generate()
	outro, _ := crypto.Generate()
	s := &Server{signer: id, peers: map[string]*pb.PeerInfo{
		"fd00:57ac::9": {IpFixo: "fd00:57ac::9"},
	}}

	// mensagem legítima assinada passa e aprende a chave (TOFU)
	m := &pb.ChatMessage{De: "fd00:57ac::9", Para: "fd00:57ac::1", Texto: "oi", Ts: 1}
	SignChatMsg(id, m)
	if !s.verifyChatMsg(m) {
		t.Fatal("mensagem assinada deveria passar")
	}
	if s.peers["fd00:57ac::9"].IdPubkey != id.PublicKeyB64() {
		t.Fatal("TOFU não aprendeu id_pubkey")
	}

	// mesma identidade, texto adulterado → rejeita
	m2 := &pb.ChatMessage{De: "fd00:57ac::9", Para: "fd00:57ac::1", Texto: "hackeado", Ts: 1,
		Pubkey: m.Pubkey, Assinatura: m.Assinatura}
	if s.verifyChatMsg(m2) {
		t.Fatal("payload adulterado deveria falhar")
	}

	// chave diferente para mesmo ip → rejeita (sequestro de ip_fixo)
	m3 := &pb.ChatMessage{De: "fd00:57ac::9", Para: "fd00:57ac::1", Texto: "oi", Ts: 1}
	SignChatMsg(outro, m3)
	if s.verifyChatMsg(m3) {
		t.Fatal("chave divergente deveria falhar")
	}

	// sem assinatura → passa (transição legado)
	m4 := &pb.ChatMessage{De: "fd00:57ac::9", Texto: "legado"}
	if !s.verifyChatMsg(m4) {
		t.Fatal("mensagem sem assinatura deveria passar")
	}
}

func TestGroupACLFluxo(t *testing.T) {
	admin, _ := crypto.Generate()
	membro, _ := crypto.Generate()
	// admin do grupo "geral" = ::2 (aprendido da 1ª MSG_GROUP assinada)
	s := &Server{signer: admin, myIP: "fd00:57ac::2",
		peers: map[string]*pb.PeerInfo{}, groupACLs: map[string]*groupACL{}}
	s.learnGroupAdmin("geral", "fd00:57ac::2", admin.PublicKeyB64())

	// admin adiciona ::103 como membro — notice assinado pelo admin
	n := &pb.GroupNotice{Grupo: "geral", Admin: "fd00:57ac::2",
		AdminPub: admin.PublicKeyB64(), Ip: "fd00:57ac::103", Papel: "membro",
		Ts: 1, Ttl: 4}
	SignGroupNotice(admin, n)
	if !verifyGroupNotice(n) {
		t.Fatal("notice do admin deveria ter assinatura válida")
	}
	if !s.authorizedNotice(n) {
		t.Fatal("admin deveria estar autorizado")
	}
	s.applyGroupNotice(n)
	if s.groupACLs["geral"].Membros["fd00:57ac::103"] != "membro" {
		t.Fatal("membro não aplicado")
	}

	// não-admin tenta promover a secretario — rejeitado
	fake := &pb.GroupNotice{Grupo: "geral", Admin: "fd00:57ac::2",
		AdminPub: admin.PublicKeyB64(), Ip: "fd00:57ac::9", Papel: "secretario",
		Ts: 2, Ttl: 4}
	SignGroupNotice(membro, fake)
	if s.authorizedNotice(fake) {
		t.Fatal("não-admin não deveria estar autorizado")
	}

	// admin falso (AdminPub divergente) — rejeitado
	fake2 := &pb.GroupNotice{Grupo: "geral", Admin: "fd00:57ac::9",
		AdminPub: membro.PublicKeyB64(), Ip: "fd00:57ac::9", Papel: "membro",
		Ts: 3, Ttl: 4}
	SignGroupNotice(membro, fake2)
	if s.authorizedNotice(fake2) {
		t.Fatal("admin divergente deveria falhar")
	}
}
