package ui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"stahc/internal/mesh"
)

func newTestNotifier(send func(title, body string)) *notifier {
	srv := mesh.NewServer(nil, "fd00:57ac::1", 7777, nil)
	n := newNotifier(srv, newEventBus(), "fd00:57ac::1")
	n.sendFn = send
	return n
}

func TestEventBusClaims(t *testing.T) {
	b := newEventBus()
	if b.claimed("fd00:57ac::2") {
		t.Fatal("sem inscritos: não pode estar claimed")
	}
	_, unsub := b.subscribe("fd00:57ac::2")
	if !b.claimed("fd00:57ac::2") {
		t.Fatal("claimed após subscribe da própria conversa")
	}
	if b.claimed("fd00:57ac::3") {
		t.Fatal("uma conversa claimada não claima outra")
	}
	unsub()
	if b.claimed("fd00:57ac::2") {
		t.Fatal("claimed após unsubscribe")
	}
	_, u2 := b.subscribe("*")
	if !b.claimed("qualquer") {
		t.Fatal("* deve claimar qualquer conversa")
	}
	u2()
	_, u3 := b.subscribe("")
	if !b.claimed("outra") {
		t.Fatal("subscribe('') (JS legado) deve ser curinga")
	}
	u3()
}

func TestNotifierIgnoraTypingEProprio(t *testing.T) {
	var got [][2]string
	n := newTestNotifier(func(title, body string) {
		got = append(got, [2]string{title, body})
	})
	n.incoming(mesh.ChatEvent{De: "fd00:57ac::2", Typing: true})
	n.incoming(mesh.ChatEvent{De: "fd00:57ac::1", Texto: "eco próprio"})
	n.incoming(mesh.ChatEvent{De: "fd00:57ac::2", Texto: ""})
	if len(got) != 0 {
		t.Fatalf("esperava 0 avisos, got %d", len(got))
	}
	n.incoming(mesh.ChatEvent{De: "fd00:57ac::2", Texto: "olá"})
	if len(got) != 1 || got[0][1] != "olá" {
		t.Fatalf("esperava 1 aviso com texto, got %v", got)
	}
}

func TestNotifierRespeitaClaimDaPagina(t *testing.T) {
	var got []string
	n := newTestNotifier(func(title, body string) {
		got = append(got, body)
	})
	_, unsub := n.bus.subscribe("fd00:57ac::2")
	n.incoming(mesh.ChatEvent{De: "fd00:57ac::2", Texto: "com janela"})
	if len(got) != 0 {
		t.Fatalf("página apta: servidor não deve notificar, got %v", got)
	}
	unsub()
	n.incoming(mesh.ChatEvent{De: "fd00:57ac::2", Texto: "sem janela"})
	if len(got) != 1 {
		t.Fatalf("sem página: servidor deve notificar, got %v", got)
	}
	_, unsub2 := n.bus.subscribe("*")
	n.incoming(mesh.ChatEvent{De: "fd00:57ac::3", Texto: "outra"})
	if len(got) != 1 {
		t.Fatalf("curinga aberto: servidor não deve notificar, got %v", got)
	}
	unsub2()
}

func TestNotifierDedupRajada(t *testing.T) {
	var got int
	n := newTestNotifier(func(title, body string) { got++ })
	n.incoming(mesh.ChatEvent{De: "fd00:57ac::2", Texto: "1"})
	n.incoming(mesh.ChatEvent{De: "fd00:57ac::2", Texto: "2"})
	if got != 1 {
		t.Fatalf("rajada deve virar 1 aviso, got %d", got)
	}
	n.incoming(mesh.ChatEvent{De: "fd00:57ac::3", Texto: "3"})
	if got != 2 {
		t.Fatalf("conversa nova deve avisar, got %d", got)
	}
}

func TestNotifierGrupo(t *testing.T) {
	var got [][2]string
	n := newTestNotifier(func(title, body string) {
		got = append(got, [2]string{title, body})
	})
	n.incoming(mesh.ChatEvent{Grupo: "time", De: "fd00:57ac::2", Texto: "oi"})
	if len(got) != 1 || !strings.Contains(got[0][0], "time") {
		t.Fatalf("título do grupo, got %v", got)
	}
	_, unsub := n.bus.subscribe("grupo:time")
	n.incoming(mesh.ChatEvent{Grupo: "time", De: "fd00:57ac::2", Texto: "oi2"})
	unsub()
	if len(got) != 1 {
		t.Fatalf("grupo claimado não deve notificar, got %v", got)
	}
}

func TestAPINotify(t *testing.T) {
	srv := mesh.NewServer(nil, "fd00:57ac::1", 7777, nil)
	bus := newEventBus()
	var got [][2]string
	n := newNotifier(srv, bus, "fd00:57ac::1")
	n.sendFn = func(title, body string) {
		got = append(got, [2]string{title, body})
	}
	mux := http.NewServeMux()
	registerAPI(mux, srv, bus, "fd00:57ac::1", nil, n)

	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec,
			httptest.NewRequest(http.MethodPost, "/api/notify", strings.NewReader(body)))
		return rec
	}
	if rec := post(`{"conv":"g:time","title":"time · ana","body":"oi"}`); rec.Code != http.StatusOK {
		t.Fatalf("notify: %d %s", rec.Code, rec.Body.String())
	}
	if len(got) != 1 || got[0][0] != "time · ana" {
		t.Fatalf("aviso não disparou: %v", got)
	}
	// mesma conversa em rajada (chave normalizada) → dedup
	if rec := post(`{"conv":"grupo:time","title":"time · ana","body":"outra"}`); rec.Code != http.StatusOK {
		t.Fatalf("notify 2: %d", rec.Code)
	}
	if len(got) != 1 {
		t.Fatalf("dedup falhou: %v", got)
	}
	if rec := post(`{"conv":"x","title":"","body":""}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("aviso vazio deveria ser 400, got %d", rec.Code)
	}
}

func TestNormalizeConv(t *testing.T) {
	cases := map[string]string{
		"":               "",
		"fd00:57ac::2":   "fd00:57ac::2",
		"grupo:x":        "grupo:x",
		"g:x":            "grupo:x",
		"fd00:57ac::2:0": "fd00:57ac::2:0",
	}
	for in, want := range cases {
		if got := normalizeConv(in); got != want {
			t.Errorf("normalizeConv(%q) = %q, want %q", in, got, want)
		}
	}
}
