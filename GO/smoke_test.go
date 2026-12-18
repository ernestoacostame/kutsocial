package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestKutSocialAllRoutesAndAdmin(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "kutsocial.db")
	store, err := OpenStore(&Config{
		DBDriver: "sqlite",
		DBPath:   dbPath,
		Domain:   "kutsocial.ernestoacosta.org",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_, _ = store.db.Exec(`INSERT INTO accounts (username, display_name, role, public_key) VALUES ('elav', 'Elav', 'admin', 'PUBKEY')`)
	_, _ = store.db.Exec(`INSERT INTO statuses (account_id, uri, content) VALUES (1, 'https://kutsocial.ernestoacosta.org/users/elav/statuses/1', 'Hola Go!')`)

	app := NewApp(&Config{
		ListenAddr:    "127.0.0.1:0",
		DataDir:       tmpDir,
		DBDriver:      "sqlite",
		DBPath:        dbPath,
		Domain:        "kutsocial.ernestoacosta.org",
		SiteTitle:     "KutSocial",
		SessionSecret: "test-secret",
	}, store)

	routes := []string{
		"/", "/home", "/local", "/public", "/explore", "/catchup",
		"/notifications", "/lists", "/collections", "/followed-hashtags",
		"/profile", "/@elav", "/statuses/1", "/search-results",
		"/assets/pages.js", "/assets/pages.css", "/assets/admin.css",
		"/api/health", "/api/v1/instance", "/api/v2/instance",
		"/api/v1/instance/peers", "/api/v1/trends/tags", "/api/v1/directory",
		"/api/v1/timelines/public", "/api/v1/timelines/home",
		"/api/v1/accounts/lookup?acct=elav", "/api/v1/search?q=Hola",
		"/.well-known/webfinger?resource=acct:elav@kutsocial.ernestoacosta.org",
		"/.well-known/host-meta", "/.well-known/nodeinfo", "/nodeinfo/2.0", "/nodeinfo/2.1",
		"/users/elav", "/users/elav/outbox", "/users/elav/followers", "/users/elav/following", "/users/elav/statuses/1",
		"/admin/login",
		"/admin/dashboard/general", "/admin/dashboard/security",
		"/admin/dashboard/users", "/admin/dashboard/moderation",
		"/admin/dashboard/relays", "/admin/dashboard/update",
		"/admin/dashboard/maintenance", "/admin/dashboard/backups",
	}

	adminCookie := &http.Cookie{Name: ksAdminCookie, Value: app.signAdmin("elav")}
	for _, path := range routes {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(adminCookie)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code >= 400 {
			t.Fatalf("GET %s returned %d: %s", path, rec.Code, rec.Body.String())
		}
		if strings.TrimSpace(rec.Body.String()) == "" {
			t.Fatalf("GET %s returned empty body", path)
		}
	}
}
