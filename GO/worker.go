package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func parseRSAPrivateKeyPEM(privPEM string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(privPEM))
	if block == nil {
		return nil, fmt.Errorf("invalid PEM")
	}
	if priv, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return priv, nil
	}
	keyAny, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	rsaKey, ok := keyAny.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("not an RSA private key")
	}
	return rsaKey, nil
}

func signHTTPRequest(req *http.Request, body []byte, keyID, privPEM string) {
	if privPEM == "" || keyID == "" {
		return
	}
	priv, err := parseRSAPrivateKeyPEM(privPEM)
	if err != nil {
		log.Printf("[KutSocial Sign] failed to parse private key for %s: %v", keyID, err)
		return
	}
	sum := sha256.Sum256(body)
	digest := "SHA-256=" + base64.StdEncoding.EncodeToString(sum[:])
	dateStr := time.Now().UTC().Format(http.TimeFormat)
	u, _ := url.Parse(req.URL.String())
	req.Header.Set("Host", u.Host)
	req.Header.Set("Date", dateStr)
	req.Header.Set("Digest", digest)
	signingString := fmt.Sprintf("(request-target): post %s\nhost: %s\ndate: %s\ndigest: %s", u.RequestURI(), u.Host, dateStr, digest)
	h := sha256.Sum256([]byte(signingString))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, h[:])
	if err != nil {
		return
	}
	req.Header.Set("Signature", fmt.Sprintf(`keyId="%s",algorithm="rsa-sha256",headers="(request-target) host date digest",signature="%s"`,
		keyID, base64.StdEncoding.EncodeToString(sig)))
}

func (app *App) StartWorker() {
	app.StartWorkerWithContext(context.Background())
}

func (app *App) StartWorkerWithContext(ctx context.Context) {
	go func() {
		client := &http.Client{Timeout: 12 * time.Second}
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				app.processJobs(client)
			}
		}
	}()
}

func (app *App) processJobs(client *http.Client) {
	rows, err := app.store.db.Query(app.store.rebind(`SELECT id, inbox_url, payload, attempts FROM jobs WHERE status = 'pending' ORDER BY id ASC LIMIT 10`))
	if err != nil {
		return
	}
	type jobRow struct {
		id       int64
		inbox    string
		payload  string
		attempts int
	}
	var batch []jobRow
	for rows.Next() {
		var j jobRow
		if rows.Scan(&j.id, &j.inbox, &j.payload, &j.attempts) == nil {
			batch = append(batch, j)
		}
	}
	_ = rows.Close()

	// Use first local admin private key for signing if available
	var keyID, privPEM string
	var uname string
	_ = app.store.db.QueryRow(`SELECT username, COALESCE(private_key,'') FROM accounts WHERE (domain IS NULL OR domain = '') AND private_key != '' ORDER BY id ASC LIMIT 1`).Scan(&uname, &privPEM)
	if uname != "" && privPEM != "" {
		keyID = fmt.Sprintf("https://%s/users/%s#main-key", app.cfg.Domain, uname)
	}

	for _, j := range batch {
		// Atomic claim to prevent duplicate delivery across overlapping ticks
		res, cErr := app.store.db.Exec(app.store.rebind(`UPDATE jobs SET status = 'processing' WHERE id = ? AND status = 'pending'`), j.id)
		if cErr == nil {
			if aff, _ := res.RowsAffected(); aff == 0 {
				continue
			}
		}
		bodyBytes := []byte(j.payload)
		req, err := http.NewRequest(http.MethodPost, j.inbox, bytes.NewReader(bodyBytes))
		if err != nil {
			_, _ = app.store.db.Exec(app.store.rebind(`UPDATE jobs SET status = 'failed', last_error = ? WHERE id = ?`), err.Error(), j.id)
			continue
		}
		req.Header.Set("Content-Type", "application/activity+json")
		if !strings.Contains(j.inbox, "localhost") {
			signHTTPRequest(req, bodyBytes, keyID, privPEM)
		}
		resp, err := client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				_, _ = app.store.db.Exec(app.store.rebind(`UPDATE jobs SET status = 'completed' WHERE id = ?`), j.id)
				continue
			}
		}
		att := j.attempts + 1
		st := "pending"
		if att >= 5 {
			st = "failed"
		}
		errMsg := "HTTP error"
		if err != nil {
			errMsg = err.Error()
		}
		_, _ = app.store.db.Exec(app.store.rebind(`UPDATE jobs SET status = ?, attempts = ?, last_error = ? WHERE id = ?`), st, att, errMsg, j.id)
		log.Printf("[KutSocial Worker] job=%d inbox=%s status=%s", j.id, j.inbox, st)
	}
}
