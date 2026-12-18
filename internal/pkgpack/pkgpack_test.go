package pkgpack

import (
	"bytes"
	"testing"
)

func sampleOpts() Options {
	return Options{
		Convite:        "stahc-invite1.dGVzdA",
		IdentityPEM:    []byte("-----BEGIN STAHC ED25519 PRIVATE KEY-----\nAAAA\n-----END STAHC ED25519 PRIVATE KEY-----\n"),
		IdentityPubB64: "cHVi",
		WgPrivB64:      "d2dmcHJpdg",
		WgPubB64:       "d2dmcHVi",
		Endpoints:      []string{"100.1.2.3:9997", "100.4.5.6:9997"},
		BootstrapPub:   "Ym9vdHN0cmFw",
		IpFixo:         "fd00:57ac::100",
		Binary:         []byte("#!/bin/sh\necho stahc\n"),
	}
}

func TestRoundtrip(t *testing.T) {
	disp, unlock, err := NewUnlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseUnlock(disp); err != nil {
		t.Fatalf("ParseUnlock(display): %v", err)
	}

	data, err := Build(sampleOpts(), unlock)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte(magic)) {
		t.Fatal("magic ausente")
	}

	pkg, err := Open(data, unlock)
	if err != nil {
		t.Fatal(err)
	}
	m := pkg.Manifest
	if m.Convite != sampleOpts().Convite || m.WgPriv != "d2dmcHJpdg" ||
		m.IpFixo != "fd00:57ac::100" || m.BootstrapPub != "Ym9vdHN0cmFw" ||
		len(m.Endpoints) != 2 || m.Binario != "stahc" {
		t.Fatalf("manifest divergente: %+v", m)
	}
	if !bytes.Equal(pkg.IdentityPEM, sampleOpts().IdentityPEM) {
		t.Fatal("identity PEM divergente")
	}
	if !bytes.Equal(pkg.Binary, sampleOpts().Binary) {
		t.Fatal("binário divergente")
	}
}

func TestWrongUnlock(t *testing.T) {
	_, unlock, _ := NewUnlock()
	data, err := Build(sampleOpts(), unlock)
	if err != nil {
		t.Fatal(err)
	}
	_, other, _ := NewUnlock()
	if _, err := Open(data, other); err == nil {
		t.Fatal("unlock errado deveria falhar")
	}
}

func TestTamper(t *testing.T) {
	_, unlock, _ := NewUnlock()
	data, err := Build(sampleOpts(), unlock)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] ^= 0xff
	if _, err := Open(data, unlock); err == nil {
		t.Fatal("arquivo adulterado deveria falhar")
	}
}

func TestParseUnlockRaw(t *testing.T) {
	disp, raw, _ := NewUnlock()
	got, err := ParseUnlock(disp)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatal("unlock decodificado diverge")
	}
}
