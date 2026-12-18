package ui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"stahc/internal/mesh"
)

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

func TestAPINotifyToastHTML(t *testing.T) {
	srv := mesh.NewServer(nil, "fd00:57ac::1", 7777, nil)
	bus := newEventBus()
	mux := http.NewServeMux()
	registerAPI(mux, srv, bus, "fd00:57ac::1", nil)

	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec,
			httptest.NewRequest(http.MethodPost, "/api/notify", strings.NewReader(body)))
		return rec
	}
	// com toast HTML: renderiza o template com placeholders
	rec := post(`{"conv":"g:time","title":"time · ana","body":"oi","toast":"<b>{title}</b> {body} {conv}"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("notify: %d %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("esperava text/html, got %q", ct)
	}
	if body := rec.Body.String(); !strings.Contains(body, "time · ana") ||
		!strings.Contains(body, "grupo:time") {
		t.Fatalf("placeholders não substituídos: %s", body)
	}
	// sem toast: ok, sem notificação desktop (removida)
	if rec := post(`{"conv":"fd00:57ac::2","title":"ana","body":"oi"}`); rec.Code != http.StatusOK {
		t.Fatalf("notify sem toast: %d", rec.Code)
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
