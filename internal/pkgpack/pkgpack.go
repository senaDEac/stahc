// Package pkgpack implementa o convite-pacote (docs/protocolo.md §2.2):
// um container único e autocontido com a identidade Ed25519 do novo
// membro, o convite assinado, o par de chaves WireGuard e os metadados
// de bootstrap. Opcionalmente embute o binário do app.
//
// Formato do arquivo (.stahcpkg):
//
//	magic "STCP" | versao(1) | nonce(12) | AES-256-GCM(tar)
//
// chave = SHA256("stahc/pkg/v1" || unlock)
//
// O unlock é um segredo de 32 bytes que viaja JUNTO ao pacote (ex.:
// fragmento da URL de download ou mensagem separada) — nunca dentro
// do arquivo. A derivação por pacote (credencial || chave_privada ||
// salt) do §2.2 vale para arquivos em repouso do membro já instalado;
// no pacote distribuído ela seria circular, pois o conteúdo a abrir
// contém a própria chave privada.
package pkgpack

import (
	"archive/tar"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"time"
)

const (
	magic        = "STCP"
	version      = 1
	keyDomain    = "stahc/pkg/v1"
	unlockPrefx  = "stahc-key1."
	manifestName = "manifest.json"
	identityName = "identity.key"
	binaryName   = "stahc" // + ".exe" no Windows
)

// pkgReadme vai dentro de todo .stahcpkg — instruções de firewall
// para o primeiro boot (o nó cria a iface stahcN e precisa das regras).
const pkgReadme = `STAHC — pacote de entrada na malha
=====================================

1) Descompacte e execute:  ./stahc join -pkg <este-arquivo> -key "<senha>"
   (ou abra o app — ele pede a senha do pacote)

2) Firewall — libere UMA vez (exemplo ufw):
     sudo ufw allow in on stahc+ 
     sudo ufw allow out on stahc+
   ou por porta: UDP 51820-51830 (WireGuard) e TCP 7777 (malha)
   na interface stahc*. Sem isso, peers não se alcançam.

3) Um nó WireGuard por máquina — não rode dois joins/wg no mesmo host.

4) Seus dados ficam em ~/.config/stahc (0600): identidade, contatos,
   grupos, histórico cifrado. Backup: stahc backup -state <member.json>
`

// Manifest é o manifest.json dentro do pacote.
type Manifest struct {
	Versao        int      `json:"versao"`
	Convite       string   `json:"convite"`                 // convite serializado assinado
	IdentidadePub string   `json:"identidade_pub"`          // Ed25519 do novo membro (b64url)
	WgPriv        string   `json:"wg_priv"`                 // WG privada (b64 std)
	WgPub         string   `json:"wg_pub"`                  // WG pública (b64 std)
	IpFixo        string   `json:"ip_fixo,omitempty"`       // reserva informativa; bootstrap confirma
	BootstrapPub  string   `json:"bootstrap_pub,omitempty"` // DH25519 do bootstrap p/ pinning (b64 std)
	Endpoints     []string `json:"endpoints"`               // bootstrap host:port, em ordem de tentativa
	EmitidoEm     int64    `json:"emitido_em"`
	Binario       string   `json:"binario,omitempty"` // nome do binário embutido no tar
}

// Options são os insumos para Build.
type Options struct {
	Convite        string
	IdentityPEM    []byte // PEM Ed25519 do novo membro
	IdentityPubB64 string
	WgPrivB64      string
	WgPubB64       string
	IpFixo         string // opcional
	BootstrapPub   string // opcional — pubkey DH do bootstrap p/ pinning
	Endpoints      []string
	Binary         []byte // opcional — app embutido
}

// Package é um convite-pacote aberto.
type Package struct {
	Manifest    Manifest
	IdentityPEM []byte
	Binary      []byte
	BinaryName  string
}

// NewUnlock gera um segredo de desbloqueio (32 bytes) e sua forma
// exibível "stahc-key1.<base64url>".
func NewUnlock() (display string, raw []byte, err error) {
	raw = make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		return "", nil, err
	}
	return unlockPrefx + base64.RawURLEncoding.EncodeToString(raw), raw, nil
}

// ParseUnlock decodifica a forma exibível (ou o base64 cru) para os
// 32 bytes do segredo.
func ParseUnlock(s string) ([]byte, error) {
	str := strings.TrimSpace(s)
	if len(str) > len(unlockPrefx) && str[:len(unlockPrefx)] == unlockPrefx {
		str = str[len(unlockPrefx):]
	}
	raw, err := base64.RawURLEncoding.DecodeString(str)
	if err != nil {
		return nil, fmt.Errorf("unlock inválido: %w", err)
	}
	if len(raw) != 32 {
		return nil, errors.New("unlock deve ter 32 bytes")
	}
	return raw, nil
}

func deriveKey(unlock []byte) []byte {
	sum := sha256.Sum256(append([]byte(keyDomain+"\x00"), unlock...))
	return sum[:]
}

// Build monta o tar do pacote, cifra com AES-256-GCM e devolve o
// arquivo .stahcpkg pronto para gravar (0600).
func Build(opts Options, unlock []byte) ([]byte, error) {
	if opts.Convite == "" || len(opts.IdentityPEM) == 0 || opts.WgPrivB64 == "" ||
		opts.WgPubB64 == "" || opts.IdentityPubB64 == "" || len(opts.Endpoints) == 0 {
		return nil, errors.New("opções incompletas para o pacote")
	}
	if len(unlock) != 32 {
		return nil, errors.New("unlock deve ter 32 bytes")
	}

	binName := ""
	if len(opts.Binary) > 0 {
		binName = binaryName
		if runtime.GOOS == "windows" {
			binName += ".exe"
		}
	}
	m := Manifest{
		Versao:        version,
		Convite:       opts.Convite,
		IdentidadePub: opts.IdentityPubB64,
		WgPriv:        opts.WgPrivB64,
		WgPub:         opts.WgPubB64,
		IpFixo:        opts.IpFixo,
		BootstrapPub:  opts.BootstrapPub,
		Endpoints:     opts.Endpoints,
		EmitidoEm:     time.Now().Unix(),
		Binario:       binName,
	}
	mraw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}

	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
	files := []struct {
		name string
		data []byte
	}{
		{manifestName, mraw},
		{identityName, opts.IdentityPEM},
		{"LEIAME.txt", []byte(pkgReadme)},
	}
	if len(opts.Binary) > 0 {
		files = append(files, struct {
			name string
			data []byte
		}{binName, opts.Binary})
	}
	for _, f := range files {
		if err := tw.WriteHeader(&tar.Header{
			Name: f.name, Mode: 0o600, Size: int64(len(f.data)),
		}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(deriveKey(unlock))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(magic)+1+len(nonce)+len(tarBuf.Bytes())+gcm.Overhead())
	out = append(out, magic...)
	out = append(out, version)
	out = append(out, nonce...)
	out = gcm.Seal(out, nonce, tarBuf.Bytes(), nil)
	return out, nil
}

// Open descriptografa e extrai um .stahcpkg.
func Open(data, unlock []byte) (*Package, error) {
	if len(unlock) != 32 {
		return nil, errors.New("unlock deve ter 32 bytes")
	}
	headLen := len(magic) + 1 + 12 // magic + versão + nonce GCM
	if len(data) < headLen || string(data[:len(magic)]) != magic {
		return nil, errors.New("não é um convite-pacote stahc")
	}
	if data[len(magic)] != version {
		return nil, fmt.Errorf("versão de pacote não suportada: %d", data[len(magic)])
	}
	nonce := data[len(magic)+1 : headLen]
	ct := data[headLen:]

	block, err := aes.NewCipher(deriveKey(unlock))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, errors.New("falha ao abrir o pacote — unlock incorreto ou arquivo corrompido")
	}

	pkg := &Package{}
	tr := tar.NewReader(bytes.NewReader(plain))
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("tar inválido: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		body, err := io.ReadAll(io.LimitReader(tr, 512<<20)) // 512 MiB teto por arquivo
		if err != nil {
			return nil, err
		}
		switch hdr.Name {
		case manifestName:
			if err := json.Unmarshal(body, &pkg.Manifest); err != nil {
				return nil, fmt.Errorf("manifest inválido: %w", err)
			}
		case identityName:
			pkg.IdentityPEM = body
		default:
			if pkg.Manifest.Binario != "" && hdr.Name == pkg.Manifest.Binario {
				pkg.Binary = body
				pkg.BinaryName = hdr.Name
			}
		}
	}
	if pkg.Manifest.Convite == "" || len(pkg.IdentityPEM) == 0 {
		return nil, errors.New("pacote incompleto (manifest/identidade ausentes)")
	}
	return pkg, nil
}
