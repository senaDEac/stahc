package crypto

import "testing"

func TestEncryptStoreRoundtrip(t *testing.T) {
	id, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	k := id.StoreKey()
	plain := []byte(`{"dir":"in","texto":"segredo"}`)
	enc, err := EncryptStore(k, plain)
	if err != nil {
		t.Fatal(err)
	}
	if string(enc[:len(storeMagic)]) != string(storeMagic) {
		t.Fatal("magic ausente")
	}
	dec, err := DecryptStore(k, enc)
	if err != nil {
		t.Fatal(err)
	}
	if string(dec) != string(plain) {
		t.Fatal("roundtrip divergente")
	}
}

func TestDecryptStoreChaveErrada(t *testing.T) {
	id1, _ := Generate()
	id2, _ := Generate()
	enc, _ := EncryptStore(id1.StoreKey(), []byte("x"))
	if _, err := DecryptStore(id2.StoreKey(), enc); err == nil {
		t.Fatal("chave errada deveria falhar")
	}
}

func TestDecryptStoreNaoCifrado(t *testing.T) {
	id, _ := Generate()
	if _, err := DecryptStore(id.StoreKey(), []byte(`{"a":1}`)); err == nil {
		t.Fatal("JSON puro deveria falhar como blob cifrado")
	}
}
