package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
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
		_ = app.store.db.QueryRow(app.store.rebind(`SELECT COUNT(*) FROM follows WHERE target_account_id = ? AND state = 'accepted'`), acc.ID).Scan(&cnt)
		rows, _ := app.store.db.Query(app.store.rebind(`SELECT COALESCE(NULLIF(a.url,''), 'https://' || a.domain || '/users/' || a.username) FROM follows f JOIN accounts a ON a.id = f.account_id WHERE f.target_account_id = ? AND f.state = 'accepted' LIMIT 40`), acc.ID)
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
		_ = app.store.db.QueryRow(app.store.rebind(`SELECT COUNT(*) FROM follows WHERE account_id = ? AND state = 'accepted'`), acc.ID).Scan(&cnt)
		rows, _ := app.store.db.Query(app.store.rebind(`SELECT COALESCE(NULLIF(a.url,''), 'https://' || a.domain || '/users/' || a.username) FROM follows f JOIN accounts a ON a.id = f.target_account_id WHERE f.account_id = ? AND f.state = 'accepted' LIMIT 40`), acc.ID)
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
	req, _ := http.NewRequest(http.MethodGet, actorURL, nil)
	req.Header.Set("Accept", "application/activity+json, application/ld+json")
	ar, err := client.Do(req)
	if err != nil || ar.StatusCode >= 400 {
		return nil, fmt.Errorf("actor fetch failed")
	}
	defer ar.Body.Close()
	var actor struct {
		ID                string `json:"id"`
		PreferredUsername string `json:"preferredUsername"`
		Name              string `json:"name"`
		Summary           string `json:"summary"`
		Inbox             string `json:"inbox"`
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
	if actor.PreferredUsername == "" {
		actor.PreferredUsername = uname
	}
	if actor.Name == "" {
		actor.Name = actor.PreferredUsername
	}
	id, err := app.store.insertReturningID(
		`INSERT INTO accounts (username, domain, display_name, note, avatar, header, public_key, inbox_url, url, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		actor.PreferredUsername, dom, actor.Name, actor.Summary, actor.Icon.URL, actor.Image.URL, actor.PublicKey.PublicKeyPem, actor.Inbox, actor.ID, time.Now().UTC().Format(time.RFC3339),
	)
	if err != nil {
		return nil, err
	}
	return app.store.GetAccountByID(id)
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
