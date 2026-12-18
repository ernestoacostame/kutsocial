package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestKutSocialParityRoutes(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &Config{
		ListenAddr:    "127.0.0.1:0",
		DataDir:       tmpDir,
		DBDriver:      "sqlite",
		DBPath:        filepath.Join(tmpDir, "kutsocial.db"),
		Domain:        "localhost",
		SiteTitle:     "KutSocial Parity",
		SessionSecret: "test-secret",
	}
	store, err := OpenStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	app := NewApp(cfg, store)

	// /p redirect & /p/* partial routes
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/p", nil))
	if rec.Code != 302 {
		t.Fatalf("/p expected 302, got %d", rec.Code)
	}

	for _, path := range []string{"/p/public", "/p/home", "/p/catchup", "/p/local", "/p/notifications", "/p/lists", "/p/collections", "/p/followed-hashtags", "/p/profile", "/p/users-list"} {
		r2 := httptest.NewRecorder()
		app.ServeHTTP(r2, httptest.NewRequest(http.MethodGet, path, nil))
		if r2.Code != 200 {
			t.Fatalf("GET %s returned %d", path, r2.Code)
		}
	}

	// Notification policy & proxy validation
	rPol := httptest.NewRecorder()
	app.ServeHTTP(rPol, httptest.NewRequest(http.MethodGet, "/api/v2/notifications/policy", nil))
	if rPol.Code != 200 || !strings.Contains(rPol.Body.String(), "for_not_following") {
		t.Fatalf("notifications policy unexpected: %d %s", rPol.Code, rPol.Body.String())
	}

	rProxy := httptest.NewRecorder()
	app.ServeHTTP(rProxy, httptest.NewRequest(http.MethodGet, "/api/proxy?url=invalid", nil))
	if rProxy.Code != 400 {
		t.Fatalf("api/proxy invalid expected 400, got %d", rProxy.Code)
	}

	rQueue := httptest.NewRecorder()
	app.ServeHTTP(rQueue, httptest.NewRequest(http.MethodPost, "/api/v1/queue/process", nil))
	if rQueue.Code != 200 {
		t.Fatalf("queue/process expected 200, got %d", rQueue.Code)
	}

	// Unauthenticated export/mutes/blocks/domain_blocks return 401
	for _, authRoute := range []string{"/api/v1/mutes", "/api/v1/blocks", "/api/v1/domain_blocks", "/api/v1/timelines/catchup", "/api/v1/export/posts"} {
		rAuth := httptest.NewRecorder()
		app.ServeHTTP(rAuth, httptest.NewRequest(http.MethodGet, authRoute, nil))
		if rAuth.Code != 401 {
			t.Fatalf("GET %s unauthenticated expected 401, got %d", authRoute, rAuth.Code)
		}
	}
}
