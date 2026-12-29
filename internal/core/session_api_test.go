package core

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionAPIAuthMappingAndClose(t *testing.T) {
	var closed string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-secret" {
			w.WriteHeader(401)
			return
		}
		if r.Method == "DELETE" {
			closed = r.URL.Path
			w.WriteHeader(204)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"uploadTotal":44,"downloadTotal":88,"connections":[{"id":"one","metadata":{"network":"tcp","host":"site.example","destinationPort":"443","sourceIP":"127.0.0.1","sourcePort":"1234"},"start":"2026-12-29T10:00:00Z","upload":44,"download":88,"chains":["server:443","GLOBAL"]},{"id":"two","metadata":{"network":"udp","destinationIP":"2001:db8::1","destinationPort":"53"},"start":"2026-12-29T10:00:00Z","chains":["DIRECT"]}]}`))
	}))
	defer srv.Close()
	a := &sessionAPI{strings.TrimPrefix(srv.URL, "http://"), "test-secret", "server:443"}
	_, rows, err := a.snapshot(time.Now())
	if err != nil || len(rows) != 2 {
		t.Fatalf("snapshot: %v %v", rows, err)
	}
	if c := rows["one"]; c.Destination != "site.example:443" || c.Direction != "proxy" || c.Tx != 44 || c.Rx != 88 || c.Network != "TCP" || c.StartedAt.IsZero() {
		t.Fatalf("TCP: %+v", c)
	}
	if c := rows["two"]; c.Destination != "[2001:db8::1]:53" || c.Direction != "direct" || c.Association {
		t.Fatalf("UDP: %+v", c)
	}
	if err = a.close("one"); err != nil || closed != "/connections/one" {
		t.Fatalf("close %s: %v", closed, err)
	}
	if err = a.close(""); err != nil || closed != "/connections" {
		t.Fatalf("close all %s: %v", closed, err)
	}
	a.secret = "wrong"
	if _, _, err = a.snapshot(time.Now()); err == nil {
		t.Fatal("accepted unauthenticated API")
	}
}
func TestConfigureSessionAPI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	if err := os.WriteFile(path, []byte(`{"listen":"127.0.0.1:10808","mode":"global"}`), 0600); err != nil {
		t.Fatal(err)
	}
	api, err := configureSessionAPI(path, "tsudoku", "server:443")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Listen string
		API    struct{ Listen, Secret string }
	}
	if err = json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Listen != "127.0.0.1:10808" || !strings.HasPrefix(got.API.Listen, "127.0.0.1:") || got.API.Listen != api.address || got.API.Secret != api.secret || len(api.secret) != 64 {
		t.Fatal("invalid API configuration")
	}
}
