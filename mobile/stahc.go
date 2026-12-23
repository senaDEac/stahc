// Package stahc é a API gomobile do nó stahc — expõe Start/Stop para
// apps nativos (Android via VpnService; iOS via NetworkExtension no
// futuro). Compila só onde NewNodeFromFD existe (linux/android).
//
// Uso típico no app:
//
//	pfd := vpnService.establish()          // Android: VpnService
//	url, err := stahc.Start(configJSON, pfd.getFd(), filesDir)
//	// WebView carrega url ("http://127.0.0.1:<porta>")
//	stahc.Stop()
//
// configJSON (todos os campos opcionais exceto addr/priv):
//
//	{
//	  "name": "stahc0", "listen": 51820,
//	  "addr": "fd00:57ac::3/128",          // ip_fixo do membro
//	  "priv": "<wg private key base64>",
//	  "endpoint": "<ip público>:<porta udp>",
//	  "meshPort": 7777, "presenceSec": 15,
//	  "peers": [{"pub":"..","endpoint":"host:port","cidr":"fd00:57ac::2/128"}]
//	}
package stahc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"stahc/internal/blocks"
	"stahc/internal/crypto"
	"stahc/internal/mesh"
	"stahc/internal/protocol"
	pb "stahc/internal/protocol/pb"
	"stahc/internal/transport/wg"
	"stahc/internal/ui"
)

type peerCfg struct {
	Pub      string `json:"pub"`
	Endpoint string `json:"endpoint"`
	CIDR     string `json:"cidr"`
}

type config struct {
	Name        string    `json:"name"`
	Listen      int       `json:"listen"`
	Addr        string    `json:"addr"`
	Priv        string    `json:"priv"`
	Endpoint    string    `json:"endpoint"`
	MeshPort    int       `json:"meshPort"`
	PresenceSec int       `json:"presenceSec"`
	Peers       []peerCfg `json:"peers"`
}

var (
	mu     sync.Mutex
	node   *wg.Node
	ln     net.Listener
	cancel context.CancelFunc
)

// Start sobe o nó completo: WG sobre o fd do túnel + malha + UI web.
// Retorna a URL base da UI ("http://127.0.0.1:<porta>") para o app
// carregar num WebView. tunFd < 0 cria TUN próprio (só root/desktop).
// filesDir é o dir privado do app — vira o storeDir (~/.config/stahc).
func Start(configJSON string, tunFd int, filesDir string) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	if node != nil {
		return "", errors.New("nó já está rodando — chame Stop() antes")
	}

	var cfg config
	if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
		return "", fmt.Errorf("config inválida: %w", err)
	}
	if cfg.Addr == "" || cfg.Priv == "" {
		return "", errors.New("config exige addr e priv")
	}
	if cfg.Name == "" {
		cfg.Name = "stahc0"
	}
	if cfg.Listen == 0 {
		cfg.Listen = 51820
	}
	if cfg.MeshPort == 0 {
		cfg.MeshPort = 7777
	}
	if cfg.PresenceSec <= 0 {
		cfg.PresenceSec = 15
	}
	if filesDir == "" {
		return "", errors.New("filesDir vazio")
	}
	// HOME/STAHC_HOME alinham blocks.DefaultPath (UserHomeDir) e
	// crypto.Dir (STAHC_HOME) no mesmo storeDir do app.
	_ = os.Setenv("HOME", filesDir)
	_ = os.Setenv("STAHC_HOME", filepath.Join(filesDir, ".config", "stahc"))

	var n *wg.Node
	var err error
	if tunFd >= 0 {
		n, err = wg.NewNodeFromFD(cfg.Name, tunFd, cfg.Priv, cfg.Listen)
	} else {
		n, err = wg.NewNode(cfg.Name, cfg.Priv, cfg.Listen)
	}
	if err != nil {
		return "", fmt.Errorf("wg node: %w", err)
	}

	routeCIDRs := make([]string, 0, len(cfg.Peers))
	initial := make([]*pb.PeerInfo, 0, len(cfg.Peers))
	for _, p := range cfg.Peers {
		if p.Pub == "" || p.CIDR == "" {
			continue
		}
		if err := n.AddPeer(p.Pub, p.Endpoint, p.CIDR, 25); err != nil {
			n.Close()
			return "", fmt.Errorf("peer %s: %w", p.CIDR, err)
		}
		routeCIDRs = append(routeCIDRs, p.CIDR)
		initial = append(initial, &pb.PeerInfo{
			WgPubkey: p.Pub,
			Endpoint: p.Endpoint,
			IpFixo:   strings.SplitN(p.CIDR, "/", 2)[0],
		})
	}
	// No Android é no-op (VpnService.Builder já configurou); no
	// desktop aplica addr/rotas via netlink.
	if err := n.Configure(cfg.Addr, routeCIDRs); err != nil {
		n.Close()
		return "", fmt.Errorf("configure: %w", err)
	}

	myIP := strings.SplitN(cfg.Addr, "/", 2)[0]
	l, err := protocol.Listen(net.JoinHostPort(myIP, strconv.Itoa(cfg.MeshPort)))
	if err != nil {
		n.Close()
		return "", fmt.Errorf("mesh listen: %w", err)
	}

	srv := mesh.NewServer(n, myIP, cfg.MeshPort, initial)
	if pub, err := n.PublicKey(); err == nil {
		srv.SetSelf(&pb.PeerInfo{WgPubkey: pub, IpFixo: myIP, Endpoint: cfg.Endpoint})
	} else {
		n.Close()
		l.Close()
		return "", fmt.Errorf("wg pubkey: %w", err)
	}
	if id, err := crypto.LoadOrCreate(); err == nil {
		srv.SetSigner(id)
	}
	if bp := blocksDefault(); bp != "" {
		if bl, err := blocks.Open(bp); err == nil {
			srv.SetBlocks(bl)
			srv.SetStoreDir(filepath.Dir(bp))
			if cl, err := blocks.Open(filepath.Join(filepath.Dir(bp), "contacts.json")); err == nil {
				srv.SetContacts(cl)
			}
			if gl, err := blocks.Open(filepath.Join(filepath.Dir(bp), "groups.json")); err == nil {
				srv.SetGroups(gl)
			}
			srv.LoadProfile()
			srv.LoadAvatar()
		}
	}

	ctx, cancelFn := context.WithCancel(context.Background())
	go srv.Serve(l)
	go srv.RunHeartbeat(time.Duration(cfg.PresenceSec) * time.Second)
	go func() {
		time.Sleep(2 * time.Second)
		srv.BroadcastAssets()
		srv.BroadcastUpdates()
	}()
	go func() {
		<-ctx.Done()
		l.Close()
	}()

	base := ui.RunChat(srv, myIP)
	if base == "" {
		cancelFn()
		n.Close()
		return "", errors.New("ui web não subiu")
	}

	node, ln, cancel = n, l, cancelFn
	return base, nil
}

// Stop derruba o nó (WG + malha). A UI web morre junto com o processo
// no Android; num embed maior seria o httpSrv.Close().
func Stop() {
	mu.Lock()
	defer mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if node != nil {
		node.Close()
		node = nil
	}
	ln = nil
	cancel = nil
}

// Running reporta se o nó está no ar.
func Running() bool {
	mu.Lock()
	defer mu.Unlock()
	return node != nil
}

func blocksDefault() string {
	p, err := blocks.DefaultPath()
	if err != nil {
		return ""
	}
	return p
}
