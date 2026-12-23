package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestProxyBlocksLoopbackAndPrivateTargets(t *testing.T) {
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "internal-secret")
	}))
	defer internal.Close()

	tmpDir := t.TempDir()
	cfg := &Config{
		ListenAddr:    "127.0.0.1:0",
		DataDir:       tmpDir,
		DBDriver:      "sqlite",
		DBPath:        filepath.Join(tmpDir, "kutsocial.db"),
		Domain:        "localhost",
		SiteTitle:     "Test",
		SessionSecret: "test-secret",
	}
	store, err := OpenStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	app := NewApp(cfg, store)

	targets := []string{
		internal.URL + "/secret",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/",
		"http://127.0.0.1/",
		"http://localhost/",
		"http://[::1]/",
		"http://0.0.0.0/",
		"http://100.64.0.1/",
		"http://user:pass@example.com/",
	}
	for _, target := range targets {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/proxy?url="+target, nil))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("GET /api/proxy?url=%s expected 400, got %d (body=%q)", target, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Content-Security-Policy") != "sandbox" {
			t.Fatalf("expected sandbox CSP for %s", target)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("expected nosniff for %s", target)
		}
	}
}
