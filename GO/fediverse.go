package main

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

func (app *App) handleNodeInfo21(w http.ResponseWriter, r *http.Request) {
	users, posts := app.store.Counts()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"version": "2.1",
		"software": map[string]any{
			"name":       "kutsocial",
			"version":    appVersion + "-go",
			"repository": "https://github.com/ernestoacostame/kutsocial",
		},
		"protocols":         []string{"activitypub"},
		"openRegistrations": false,
		"usage": map[string]any{
			"users":      map[string]int{"total": users, "activeMonth": users, "activeHalfyear": users},
			"localPosts": posts,
		},
	})
}

func (app *App) handleAPCollection(w http.ResponseWriter, r *http.Request, username, kind string) {
	acc, err := app.store.GetAccountByUsername(username, "")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	actorURL := fmt.Sprintf("https://%s/users/%s", app.cfg.Domain, acc.Username)
	colID := actorURL + "/" + kind

	switch kind {
	case "followers":
		var cnt int
		_ = app.store.db.QueryRow(app.store.rebind(`SELECT COUNT(*) FROM follows WHERE target_account_id = ? AND status = 'accepted'`), acc.ID).Scan(&cnt)
		rows, _ := app.store.db.Query(app.store.rebind(`SELECT COALESCE(NULLIF(a.url,''), 'https://' || a.domain || '/users/' || a.username) FROM follows f JOIN accounts a ON a.id = f.account_id WHERE f.target_account_id = ? AND f.status = 'accepted' LIMIT 40`), acc.ID)
		var items []string
		if rows != nil {
			defer rows.Close()
			for rows.Next() {
				var u string
				if rows.Scan(&u) == nil && u != "" {
					items = append(items, u)
				}
			}
		}
		if items == nil {
			items = []string{}
		}
		writeAPJSON(w, http.StatusOK, map[string]any{
			"@context":     "https://www.w3.org/ns/activitystreams",
			"id":           colID,
			"type":         "OrderedCollection",
			"totalItems":   cnt,
			"orderedItems": items,
		})
	case "following":
		var cnt int
		_ = app.store.db.QueryRow(app.store.rebind(`SELECT COUNT(*) FROM follows WHERE account_id = ? AND status = 'accepted'`), acc.ID).Scan(&cnt)
		rows, _ := app.store.db.Query(app.store.rebind(`SELECT COALESCE(NULLIF(a.url,''), 'https://' || a.domain || '/users/' || a.username) FROM follows f JOIN accounts a ON a.id = f.target_account_id WHERE f.account_id = ? AND f.status = 'accepted' LIMIT 40`), acc.ID)
		var items []string
		if rows != nil {
			defer rows.Close()
			for rows.Next() {
				var u string
				if rows.Scan(&u) == nil && u != "" {
					items = append(items, u)
				}
			}
		}
		if items == nil {
			items = []string{}
		}
		writeAPJSON(w, http.StatusOK, map[string]any{
			"@context":     "https://www.w3.org/ns/activitystreams",
			"id":           colID,
			"type":         "OrderedCollection",
			"totalItems":   cnt,
			"orderedItems": items,
		})
	case "outbox":
		statuses, _ := app.store.GetTimeline(true, acc.ID, 20)
		var items []map[string]any
		for _, st := range statuses {
			items = append(items, map[string]any{
				"id":        st.URI + "/activity",
				"type":      "Create",
				"actor":     actorURL,
				"published": st.CreatedAt,
				"object": map[string]any{
					"id":           st.URI,
					"type":         "Note",
					"attributedTo": actorURL,
					"content":      st.Content,
					"published":    st.CreatedAt,
					"to":           []string{"https://www.w3.org/ns/activitystreams#Public"},
				},
			})
		}
		if items == nil {
			items = []map[string]any{}
		}
		writeAPJSON(w, http.StatusOK, map[string]any{
			"@context":     "https://www.w3.org/ns/activitystreams",
			"id":           colID,
			"type":         "OrderedCollection",
			"totalItems":   len(items),
			"orderedItems": items,
		})
	default:
		writeAPJSON(w, http.StatusOK, map[string]any{
			"@context":     "https://www.w3.org/ns/activitystreams",
			"id":           colID,
			"type":         "OrderedCollection",
			"totalItems":   0,
			"orderedItems": []any{},
		})
	}
}

func (app *App) isDomainBlocked(domain string) bool {
	if domain == "" {
		return false
	}
	var cnt int
	_ = app.store.db.QueryRow(app.store.rebind(`SELECT COUNT(*) FROM moderation_blocks WHERE type = 'domain' AND target = ?`), strings.ToLower(domain)).Scan(&cnt)
	return cnt > 0
}

func (app *App) fetchCollectionTotalItems(client *http.Client, colURL string) (int, bool) {
	if colURL == "" {
		return 0, false
	}
	req, err := http.NewRequest(http.MethodGet, colURL, nil)
	if err != nil {
		return 0, false
	}
	req.Header.Set("Accept", "application/activity+json, application/ld+json")
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode >= 400 {
		if resp != nil {
			resp.Body.Close()
		}
		return 0, false
	}
	defer resp.Body.Close()
	var col struct {
		TotalItems *int `json:"totalItems"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&col) != nil || col.TotalItems == nil {
		return 0, false
	}
	return *col.TotalItems, true
}

func (app *App) refreshRemoteActor(actorURL string, existingID int64) (*Account, error) {
	if actorURL == "" {
		return nil, fmt.Errorf("empty actor url")
	}
	client := &http.Client{Timeout: 8 * time.Second}
	req, err := http.NewRequest(http.MethodGet, actorURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/activity+json, application/ld+json")
	ar, err := client.Do(req)
	if err != nil || ar.StatusCode >= 400 {
		if ar != nil {
			ar.Body.Close()
		}
		return nil, fmt.Errorf("actor fetch failed")
	}
	defer ar.Body.Close()
	var actor struct {
		ID                string `json:"id"`
		PreferredUsername string `json:"preferredUsername"`
		Name              string `json:"name"`
		Summary           string `json:"summary"`
		Inbox             string `json:"inbox"`
		Followers         string `json:"followers"`
		Following         string `json:"following"`
		Outbox            string `json:"outbox"`
		Icon              struct {
			URL string `json:"url"`
		} `json:"icon"`
		Image struct {
			URL string `json:"url"`
		} `json:"image"`
		PublicKey struct {
			PublicKeyPem string `json:"publicKeyPem"`
		} `json:"publicKey"`
	}
	if json.NewDecoder(io.LimitReader(ar.Body, 512*1024)).Decode(&actor) != nil {
		return nil, fmt.Errorf("invalid actor json")
	}
	if actor.ID == "" {
		actor.ID = actorURL
	}
	u, _ := url.Parse(actor.ID)
	dom := ""
	if u != nil {
		dom = strings.ToLower(u.Host)
	}
	uname := actor.PreferredUsername
	if uname == "" && u != nil {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) > 0 {
			uname = parts[len(parts)-1]
		}
	}
	if actor.Name == "" {
		actor.Name = uname
	}
	followersCnt, hasFollowers := app.fetchCollectionTotalItems(client, actor.Followers)
	followingCnt, hasFollowing := app.fetchCollectionTotalItems(client, actor.Following)
	statusesCnt, hasStatuses := app.fetchCollectionTotalItems(client, actor.Outbox)

	if existingID > 0 {
		_, err = app.store.db.Exec(app.store.rebind(
			`UPDATE accounts SET display_name = ?, note = ?, avatar = ?, header = ?, public_key = ?, inbox_url = ?, url = ? WHERE id = ?`,
		), actor.Name, actor.Summary, actor.Icon.URL, actor.Image.URL, actor.PublicKey.PublicKeyPem, actor.Inbox, actor.ID, existingID)
		if hasFollowers {
			_, _ = app.store.db.Exec(app.store.rebind(`UPDATE accounts SET followers_count = ? WHERE id = ?`), followersCnt, existingID)
		}
		if hasFollowing {
			_, _ = app.store.db.Exec(app.store.rebind(`UPDATE accounts SET following_count = ? WHERE id = ?`), followingCnt, existingID)
		}
		if hasStatuses {
			_, _ = app.store.db.Exec(app.store.rebind(`UPDATE accounts SET statuses_count = ? WHERE id = ?`), statusesCnt, existingID)
		}
		if err != nil {
			return nil, err
		}
		return app.store.GetAccountByID(existingID)
	}
	id, err := app.store.insertReturningID(
		`INSERT INTO accounts (username, domain, display_name, note, avatar, header, public_key, inbox_url, url, followers_count, following_count, statuses_count, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		uname, dom, actor.Name, actor.Summary, actor.Icon.URL, actor.Image.URL, actor.PublicKey.PublicKeyPem, actor.Inbox, actor.ID, followersCnt, followingCnt, statusesCnt, time.Now().UTC().Format(time.RFC3339),
	)
	if err != nil {
		return nil, err
	}
	return app.store.GetAccountByID(id)
}

func (app *App) resolveRemoteActor(acct string) (*Account, error) {
	acct = strings.TrimPrefix(strings.TrimSpace(acct), "@")
	parts := strings.SplitN(acct, "@", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, fmt.Errorf("invalid acct")
	}
	uname, dom := parts[0], strings.ToLower(parts[1])
	if app.isDomainBlocked(dom) {
		return nil, fmt.Errorf("domain blocked")
	}
	if existing, err := app.store.GetAccountByUsername(uname, dom); err == nil {
		needsRefresh := existing.Avatar == "" || strings.HasSuffix(existing.Avatar, "/favicon.svg") || existing.Header == "" || existing.FollowersCnt == 0
		if !needsRefresh {
			return existing, nil
		}
		if existing.URL != "" && !strings.Contains(existing.URL, "/@") {
			if refreshed, rErr := app.refreshRemoteActor(existing.URL, existing.ID); rErr == nil {
				return refreshed, nil
			}
		}
		client := &http.Client{Timeout: 8 * time.Second}
		wfURL := fmt.Sprintf("https://%s/.well-known/webfinger?resource=%s", dom, url.QueryEscape("acct:"+uname+"@"+dom))
		if resp, wErr := client.Get(wfURL); wErr == nil && resp.StatusCode < 400 {
			defer resp.Body.Close()
			var wf struct {
				Links []struct {
					Rel  string `json:"rel"`
					Type string `json:"type"`
					Href string `json:"href"`
				} `json:"links"`
			}
			if json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&wf) == nil {
				for _, l := range wf.Links {
					if l.Rel == "self" && strings.Contains(l.Type, "json") && l.Href != "" {
						if refreshed, rErr := app.refreshRemoteActor(l.Href, existing.ID); rErr == nil {
							return refreshed, nil
						}
						break
					}
				}
			}
		}
		return existing, nil
	}

	client := &http.Client{Timeout: 8 * time.Second}
	wfURL := fmt.Sprintf("https://%s/.well-known/webfinger?resource=%s", dom, url.QueryEscape("acct:"+uname+"@"+dom))
	resp, err := client.Get(wfURL)
	if err != nil || resp.StatusCode >= 400 {
		return nil, fmt.Errorf("webfinger failed")
	}
	defer resp.Body.Close()
	var wf struct {
		Links []struct {
			Rel  string `json:"rel"`
			Type string `json:"type"`
			Href string `json:"href"`
		} `json:"links"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&wf) != nil {
		return nil, fmt.Errorf("invalid webfinger")
	}
	var actorURL string
	for _, l := range wf.Links {
		if l.Rel == "self" && strings.Contains(l.Type, "json") && l.Href != "" {
			actorURL = l.Href
			break
		}
	}
	if actorURL == "" {
		return nil, fmt.Errorf("no self link")
	}
	return app.refreshRemoteActor(actorURL, 0)
}

func (app *App) enqueueFollowRemote(local, remote *Account, unfollow bool) {
	if local == nil || remote == nil || remote.InboxURL == "" {
		return
	}
	actorURL := fmt.Sprintf("https://%s/users/%s", app.cfg.Domain, local.Username)
	targetURL := remote.URL
	if targetURL == "" {
		targetURL = fmt.Sprintf("https://%s/users/%s", remote.Domain, remote.Username)
	}
	followObj := map[string]any{
		"@context": "https://www.w3.org/ns/activitystreams",
		"id":       actorURL + "/follow/" + strconv.FormatInt(remote.ID, 10),
		"type":     "Follow",
		"actor":    actorURL,
		"object":   targetURL,
	}
	if unfollow {
		app.store.EnqueueJob("Undo", remote.InboxURL, map[string]any{
			"@context": "https://www.w3.org/ns/activitystreams",
			"id":       actorURL + "/undo-follow/" + randHex(6),
			"type":     "Undo",
			"actor":    actorURL,
			"object":   followObj,
		})
		return
	}
	app.store.EnqueueJob("Follow", remote.InboxURL, followObj)
}

func (app *App) enqueueStatusInteractionJob(local *Account, st *Status, actType string, undo bool) {
	if local == nil || st == nil || st.Account.InboxURL == "" {
		return
	}
	actorURL := fmt.Sprintf("https://%s/users/%s", app.cfg.Domain, local.Username)
	obj := map[string]any{
		"@context": "https://www.w3.org/ns/activitystreams",
		"id":       actorURL + "/" + strings.ToLower(actType) + "/" + strconv.FormatInt(st.ID, 10),
		"type":     actType,
		"actor":    actorURL,
		"object":   st.URI,
	}
	if undo {
		app.store.EnqueueJob("Undo", st.Account.InboxURL, map[string]any{
			"@context": "https://www.w3.org/ns/activitystreams",
			"id":       actorURL + "/undo-" + strings.ToLower(actType) + "/" + randHex(6),
			"type":     "Undo",
			"actor":    actorURL,
			"object":   obj,
		})
		return
	}
	app.store.EnqueueJob(actType, st.Account.InboxURL, obj)
}

func (app *App) enqueueStatusDeleteJob(acc *Account, uri string) {
	if acc == nil || uri == "" {
		return
	}
	actorURL := fmt.Sprintf("https://%s/users/%s", app.cfg.Domain, acc.Username)
	act := map[string]any{
		"@context": "https://www.w3.org/ns/activitystreams",
		"id":       uri + "#delete",
		"type":     "Delete",
		"actor":    actorURL,
		"object":   map[string]any{"id": uri, "type": "Tombstone"},
	}
	rows, _ := app.store.db.Query(app.store.rebind(`SELECT DISTINCT a.inbox_url FROM follows f JOIN accounts a ON a.id = f.account_id WHERE f.target_account_id = ? AND a.inbox_url != ''`), acc.ID)
	if rows != nil {
		defer rows.Close()
		for rows.Next() {
			var inb string
			if rows.Scan(&inb) == nil {
				app.store.EnqueueJob("Delete", inb, act)
			}
		}
	}
}

type apPubKeyCacheEntry struct {
	pem       string
	expiresAt time.Time
}

var (
	apPubKeyCacheMu sync.Mutex
	apPubKeyCache   = map[string]apPubKeyCacheEntry{}
)

func (app *App) verifyInboundHTTPSignature(r *http.Request, body []byte) bool {
	sigHdr := r.Header.Get("Signature")
	if sigHdr == "" {
		return true
	}
	params := map[string]string{}
	for _, part := range strings.Split(sigHdr, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) == 2 {
			params[strings.ToLower(strings.TrimSpace(kv[0]))] = strings.Trim(strings.TrimSpace(kv[1]), `"`)
		}
	}
	keyID := params["keyid"]
	sigB64 := params["signature"]
	hdrList := params["headers"]
	if keyID == "" || sigB64 == "" {
		return false
	}
	if hdrList == "" {
		hdrList = "date"
	}
	if dateHdr := r.Header.Get("Date"); dateHdr != "" {
		if t, err := http.ParseTime(dateHdr); err == nil {
			diff := time.Since(t)
			if diff < 0 {
				diff = -diff
			}
			if diff > 12*time.Hour {
				return false
			}
		} else {
			return false
		}
	}
	sigBytes, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return false
	}

	// Verify Digest if signed
	if dig := r.Header.Get("Digest"); dig != "" {
		sum := sha256.Sum256(body)
		expected := "SHA-256=" + base64.StdEncoding.EncodeToString(sum[:])
		if !strings.EqualFold(dig, expected) {
			return false
		}
	}

	actorURL := strings.Split(keyID, "#")[0]
	var pubPEM string
	apPubKeyCacheMu.Lock()
	if ent, ok := apPubKeyCache[actorURL]; ok && time.Now().Before(ent.expiresAt) {
		pubPEM = ent.pem
	}
	apPubKeyCacheMu.Unlock()
	if pubPEM == "" {
		_ = app.store.db.QueryRow(app.store.rebind(`SELECT COALESCE(public_key,'') FROM accounts WHERE url = ? LIMIT 1`), actorURL).Scan(&pubPEM)
	}
	if pubPEM == "" {
		req, _ := http.NewRequest(http.MethodGet, actorURL, nil)
		req.Header.Set("Accept", "application/activity+json, application/ld+json")
		if resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req); err == nil {
			defer resp.Body.Close()
			var actor struct {
				PublicKey struct {
					PublicKeyPem string `json:"publicKeyPem"`
				} `json:"publicKey"`
			}
			if json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&actor) == nil {
				pubPEM = actor.PublicKey.PublicKeyPem
			}
		}
	}
	if pubPEM == "" {
		return false
	}
	apPubKeyCacheMu.Lock()
	apPubKeyCache[actorURL] = apPubKeyCacheEntry{pem: pubPEM, expiresAt: time.Now().Add(15 * time.Minute)}
	apPubKeyCacheMu.Unlock()
	block, _ := pem.Decode([]byte(pubPEM))
	if block == nil {
		return false
	}
	pubAny, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return false
	}
	pubRSA, ok := pubAny.(*rsa.PublicKey)
	if !ok {
		return false
	}

	var lines []string
	for _, h := range strings.Fields(hdrList) {
		hl := strings.ToLower(h)
		if hl == "(request-target)" {
			lines = append(lines, fmt.Sprintf("(request-target): %s %s", strings.ToLower(r.Method), r.URL.RequestURI()))
		} else if hl == "host" {
			host := r.Header.Get("Host")
			if host == "" {
				host = r.Host
			}
			lines = append(lines, "host: "+host)
		} else {
			lines = append(lines, hl+": "+r.Header.Get(h))
		}
	}
	signingStr := strings.Join(lines, "\n")
	digest := sha256.Sum256([]byte(signingStr))
	return rsa.VerifyPKCS1v15(pubRSA, crypto.SHA256, digest[:], sigBytes) == nil
}
