package ui

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"stahc/internal/mesh"
)

func testMux() *http.ServeMux {
	srv := mesh.NewServer(nil, "fd00:57ac::1", 7777, nil)
	mux := http.NewServeMux()
	registerAPI(mux, srv, newEventBus(), "fd00:57ac::1", nil, nil)
	return mux
}

func TestStaticEmbedded(t *testing.T) {
	for _, name := range []string{"static/default/index.html",
		"static/default/assets/js/app.js", "static/default/assets/css/style.css",
		"static/default/contacts.html", "static/default/assets/js/contacts.js",
		"static/default/chat.html", "static/default/assets/js/chat.js"} {
		if _, err := fs.ReadFile(webAssets, name); err != nil {
			t.Fatalf("asset %s não embutido: %v", name, err)
		}
	}
}

func TestAPIState(t *testing.T) {
	rec := httptest.NewRecorder()
	testMux().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/state", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("state: %d %s", rec.Code, rec.Body.String())
	}
	var st stateJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.MyIP != "fd00:57ac::1" {
		t.Fatalf("my_ip = %q", st.MyIP)
	}
}

func TestAPIHistoryEmpty(t *testing.T) {
	rec := httptest.NewRecorder()
	testMux().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/history?with=fd00:57ac::2&n=10", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("history: %d %s", rec.Code, rec.Body.String())
	}
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("history vazio esperado, got %s", rec.Body.String())
	}
}

func TestAPISendRejectsEmptyText(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/send", strings.NewReader(`{"to":"fd00:57ac::2","text":"  "}`))
	rec := httptest.NewRecorder()
	testMux().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("send vazio: %d %s", rec.Code, rec.Body.String())
	}
}
