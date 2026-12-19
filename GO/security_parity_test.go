package main

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestKutSocialSecurityAndActivityPubParity(t *testing.T) {
	dir := t.TempDir()
	cfg := &Config{
		ListenAddr:    "127.0.0.1:0",
		Domain:        "ernestoacosta.org",
		SiteTitle:     "KutSocial",
		DBDriver:      "sqlite",
		DBPath:        filepath.Join(dir, "kutsocial.db"),
		DataDir:       dir,
		SessionSecret: "sec-test-secret",
	}
	store, err := OpenStore(cfg)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.Close()
	app := NewApp(cfg, store)

	// Generate RSA keypair and encode private key as PKCS#8 (same format as PHP openssl_pkey_export)
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	pkcs8Bytes, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatalf("MarshalPKCS8PrivateKey: %v", err)
	}
	privPKCS8PEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8Bytes}))
	pubDER, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatalf("MarshalPKIXPublicKey: %v", err)
	}
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))

	actorURL := "https://remote.example/users/alice"
	_, err = store.insertReturningID(
		`INSERT INTO accounts (username, domain, display_name, url, inbox_url, public_key, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"alice", "remote.example", "Alice", actorURL, actorURL+"/inbox", pubPEM, time.Now().UTC().Format(time.RFC3339),
	)
	if err != nil {
		t.Fatalf("insert remote actor: %v", err)
	}

	body := []byte(`{"type":"Follow","actor":"https://remote.example/users/alice"}`)

	// 1. Valid PKCS#8 HTTP Signature verifies cleanly
	req := httptest.NewRequest(http.MethodPost, "https://ernestoacosta.org/users/iam/inbox", bytes.NewReader(body))
	signHTTPRequest(req, body, actorURL+"#main-key", privPKCS8PEM)
	if req.Header.Get("Signature") == "" {
		t.Fatal("signHTTPRequest failed to sign with PKCS#8 private key")
	}
	if !app.verifyInboundHTTPSignature(req, body) {
		t.Fatal("expected valid PKCS#8 HTTP Signature to pass verification")
	}

	// 2. Tampered body fails Digest verification
	if app.verifyInboundHTTPSignature(req, []byte(`{"type":"Delete"}`)) {
		t.Fatal("expected tampered body to fail Digest verification")
	}

	// 3. Expired Date (>12h) fails replay protection
	oldReq := httptest.NewRequest(http.MethodPost, "https://ernestoacosta.org/users/iam/inbox", bytes.NewReader(body))
	signHTTPRequest(oldReq, body, actorURL+"#main-key", privPKCS8PEM)
	oldReq.Header.Set("Date", time.Now().UTC().Add(-24*time.Hour).Format(http.TimeFormat))
	if app.verifyInboundHTTPSignature(oldReq, body) {
		t.Fatal("expected expired Date header to fail replay check")
	}

	// 4. WebFinger & NodeInfo 2.0
	_, _ = store.insertReturningID(
		`INSERT INTO accounts (username, domain, display_name, url, inbox_url, public_key, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"iam", "", "IAM", "https://ernestoacosta.org/users/iam", "https://ernestoacosta.org/users/iam/inbox", pubPEM, time.Now().UTC().Format(time.RFC3339),
	)
	wfRec := httptest.NewRecorder()
	app.ServeHTTP(wfRec, httptest.NewRequest(http.MethodGet, "/.well-known/webfinger?resource=acct:iam@ernestoacosta.org", nil))
	if wfRec.Code != 200 || !strings.Contains(wfRec.Body.String(), `"application/activity+json"`) {
		t.Fatalf("webfinger unexpected: %d %s", wfRec.Code, wfRec.Body.String())
	}
	niRec := httptest.NewRecorder()
	app.ServeHTTP(niRec, httptest.NewRequest(http.MethodGet, "/nodeinfo/2.0", nil))
	if niRec.Code != 200 || !strings.Contains(niRec.Body.String(), `"2.0"`) {
		t.Fatalf("nodeinfo/2.0 unexpected: %d %s", niRec.Code, niRec.Body.String())
	}

	// 5. Path traversal blocked on media/assets
	for _, bad := range []string{"/data/uploads/../config.json", "/assets/../../etc/passwd"} {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, bad, nil))
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound && rec.Code != http.StatusMovedPermanently {
			t.Fatalf("traversal %s expected 400/403/404/301, got %d", bad, rec.Code)
		}
	}
}
