package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func writeAPJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/activity+json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (app *App) handleWebfinger(w http.ResponseWriter, r *http.Request) {
	res := r.URL.Query().Get("resource")
	if !strings.HasPrefix(res, "acct:") {
		http.Error(w, "Bad resource", http.StatusBadRequest)
		return
	}
	acct := strings.TrimPrefix(res, "acct:")
	parts := strings.SplitN(acct, "@", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[1], app.cfg.Domain) {
		http.NotFound(w, r)
		return
	}
	acc, err := app.store.GetAccountByUsername(parts[0], "")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/jrd+json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"subject": "acct:" + acc.Username + "@" + app.cfg.Domain,
		"aliases": []string{
			fmt.Sprintf("https://%s/@%s", app.cfg.Domain, acc.Username),
			fmt.Sprintf("https://%s/users/%s", app.cfg.Domain, acc.Username),
		},
		"links": []map[string]string{
			{
				"rel":  "self",
				"type": "application/activity+json",
				"href": fmt.Sprintf("https://%s/users/%s", app.cfg.Domain, acc.Username),
			},
		},
	})
}

func (app *App) handleNodeInfoWellKnown(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"links": []map[string]string{
			{
				"rel":  "http://nodeinfo.diaspora.software/ns/schema/2.0",
				"href": fmt.Sprintf("https://%s/nodeinfo/2.0", app.cfg.Domain),
			},
		},
	})
}

func (app *App) handleNodeInfo20(w http.ResponseWriter, r *http.Request) {
	users, posts := app.store.Counts()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"version": "2.0",
		"software": map[string]string{
			"name":    "kutsocial",
			"version": appVersion + "-go",
		},
		"protocols":         []string{"activitypub"},
		"openRegistrations": false,
		"usage": map[string]any{
			"users":      map[string]int{"total": users, "activeMonth": users, "activeHalfyear": users},
			"localPosts": posts,
		},
	})
}

func (app *App) handleHostMeta(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xrd+xml; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><XRD xmlns="http://docs.oasis-open.org/ns/xrd-1.0"><Link rel="lrdd" template="https://%s/.well-known/webfinger?resource={uri}"/></XRD>`, app.cfg.Domain)
}

func (app *App) enqueueStatusCreateJobs(acc *Account, st *Status) {
	if acc == nil || st == nil {
		return
	}
	actorURL := fmt.Sprintf("https://%s/users/%s", app.cfg.Domain, acc.Username)
	note := map[string]any{
		"id":           st.URI,
		"type":         "Note",
		"published":    time.Now().UTC().Format(time.RFC3339),
		"attributedTo": actorURL,
		"content":      st.Content,
		"to":           []string{"https://www.w3.org/ns/activitystreams#Public"},
		"cc":           []string{actorURL + "/followers"},
	}
	act := map[string]any{
		"@context": "https://www.w3.org/ns/activitystreams",
		"id":       st.URI + "/activity",
		"type":     "Create",
		"actor":    actorURL,
		"object":   note,
		"to":       []string{"https://www.w3.org/ns/activitystreams#Public"},
		"cc":       []string{actorURL + "/followers"},
	}
	seen := map[string]bool{}
	rows, _ := app.store.db.Query(app.store.rebind(`SELECT DISTINCT a.inbox_url FROM follows f JOIN accounts a ON a.id = f.account_id WHERE f.target_account_id = ? AND a.inbox_url != ''`), acc.ID)
	if rows != nil {
		defer rows.Close()
		for rows.Next() {
			var inb string
			if rows.Scan(&inb) == nil && !seen[inb] {
				seen[inb] = true
				app.store.EnqueueJob("Create", inb, act)
			}
		}
	}
	rrows, _ := app.store.db.Query(`SELECT inbox_url FROM relays WHERE status IN ('active','accepted')`)
	if rrows != nil {
		defer rrows.Close()
		for rrows.Next() {
			var inb string
			if rrows.Scan(&inb) == nil && !seen[inb] {
				seen[inb] = true
				app.store.EnqueueJob("Create", inb, act)
			}
		}
	}
}

func (app *App) handleStatusNote(w http.ResponseWriter, r *http.Request, username, idStr string) {
	id, _ := strconv.ParseInt(idStr, 10, 64)
	st, err := app.store.GetStatusByID(id, 0)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	actorURL := fmt.Sprintf("https://%s/users/%s", app.cfg.Domain, username)
	writeAPJSON(w, http.StatusOK, map[string]any{
		"@context":     "https://www.w3.org/ns/activitystreams",
		"id":           st.URI,
		"type":         "Note",
		"published":    st.CreatedAt,
		"attributedTo": actorURL,
		"content":      st.Content,
		"url":          st.URL,
		"to":           []string{"https://www.w3.org/ns/activitystreams#Public"},
	})
}

func (app *App) handleInbox(w http.ResponseWriter, r *http.Request, targetUsername string) {
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		http.Error(w, "Bad body", http.StatusBadRequest)
		return
	}
	if !app.verifyInboundHTTPSignature(r, rawBody) {
		http.Error(w, "Invalid HTTP Signature", http.StatusUnauthorized)
		return
	}
	var act map[string]any
	if err := json.Unmarshal(rawBody, &act); err != nil {
		http.Error(w, "Bad JSON", http.StatusBadRequest)
		return
	}
	typ, _ := act["type"].(string)
	actorURI, _ := act["actor"].(string)
	if actorURI != "" {
		dom := strings.Split(strings.TrimPrefix(actorURI, "https://"), "/")[0]
		if app.isDomainBlocked(dom) {
			w.WriteHeader(http.StatusAccepted)
			return
		}
	}
	if typ == "Follow" && actorURI != "" && targetUsername != "" {
		if target, err := app.store.GetAccountByUsername(targetUsername, ""); err == nil {
			// Ensure remote actor stub exists
			parts := strings.Split(strings.TrimPrefix(actorURI, "https://"), "/")
			dom := parts[0]
			uname := parts[len(parts)-1]
			var remoteID int64
			_ = app.store.db.QueryRow(app.store.rebind(`SELECT id FROM accounts WHERE url = ? OR (username = ? AND domain = ?)`), actorURI, uname, dom).Scan(&remoteID)
			if remoteID == 0 {
				if acc, rErr := app.refreshRemoteActor(actorURI, 0); rErr == nil && acc != nil {
					remoteID = acc.ID
				} else {
					remoteID, _ = app.store.insertReturningID(
						`INSERT INTO accounts (username, domain, display_name, url, inbox_url, public_key, created_at) VALUES (?, ?, ?, ?, ?, '', ?)`,
						uname, dom, uname, actorURI, actorURI+"/inbox", time.Now().UTC().Format(time.RFC3339),
					)
				}
			}
			if remoteID > 0 {
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM follows WHERE account_id = ? AND target_account_id = ?`), remoteID, target.ID)
				_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO follows (account_id, target_account_id, status, created_at) VALUES (?, ?, 'accepted', ?)`),
					remoteID, target.ID, time.Now().UTC().Format(time.RFC3339))
				app.store.CreateNotification(target.ID, remoteID, "follow", nil)
				targetActor := fmt.Sprintf("https://%s/users/%s", app.cfg.Domain, target.Username)
				app.store.EnqueueJob("Accept", actorURI+"/inbox", map[string]any{
					"@context": "https://www.w3.org/ns/activitystreams",
					"id":       targetActor + "/accept/" + randHex(8),
					"type":     "Accept",
					"actor":    targetActor,
					"object":   act,
				})
			}
		}
	} else if typ == "Create" {
		if obj, ok := act["object"].(map[string]any); ok {
			content, _ := obj["content"].(string)
			uri, _ := obj["id"].(string)
			var mediaList []map[string]any
			if rawAtts, ok := obj["attachment"].([]any); ok {
				for idx, ra := range rawAtts {
					m, ok := ra.(map[string]any)
					if !ok {
						continue
					}
					attURL, _ := m["url"].(string)
					if attURL == "" {
						continue
					}
					mt, _ := m["mediaType"].(string)
					at := "unknown"
					if strings.HasPrefix(mt, "image/") {
						at = "image"
					} else if strings.HasPrefix(mt, "video/") {
						at = "video"
					} else if strings.HasPrefix(mt, "audio/") {
						at = "audio"
					}
					desc, _ := m["name"].(string)
					bh, _ := m["blurhash"].(string)
					mediaList = append(mediaList, map[string]any{
						"id":          fmt.Sprintf("att_%d_%d", time.Now().Unix(), idx),
						"type":        at,
						"url":         attURL,
						"preview_url": attURL,
						"remote_url":  attURL,
						"description": desc,
						"blurhash":    bh,
					})
				}
			}
			mediaJSON := "[]"
			if len(mediaList) > 0 {
				if mb, err := json.Marshal(mediaList); err == nil {
					mediaJSON = string(mb)
				}
			}
			if (content != "" || len(mediaList) > 0) && uri != "" {
				parts := strings.Split(strings.TrimPrefix(actorURI, "https://"), "/")
				dom := parts[0]
				uname := parts[len(parts)-1]
				var remoteID int64
				_ = app.store.db.QueryRow(app.store.rebind(`SELECT id FROM accounts WHERE url = ? OR (username = ? AND domain = ?)`), actorURI, uname, dom).Scan(&remoteID)
				if remoteID == 0 && dom != "" {
					if acc, err := app.refreshRemoteActor(actorURI, 0); err == nil && acc != nil {
						remoteID = acc.ID
					} else {
						remoteID, _ = app.store.insertReturningID(
							`INSERT INTO accounts (username, domain, display_name, url, inbox_url, public_key, created_at) VALUES (?, ?, ?, ?, ?, '', ?)`,
							uname, dom, uname, actorURI, actorURI+"/inbox", time.Now().UTC().Format(time.RFC3339),
						)
					}
				}
				if remoteID > 0 {
					inReplyTo, _ := obj["inReplyTo"].(string)
					visibility := "public"
					if toList, ok := obj["to"].([]any); ok {
						isPub := false
						for _, tv := range toList {
							if s, ok := tv.(string); ok && strings.Contains(s, "#Public") {
								isPub = true
								break
							}
						}
						if !isPub {
							visibility = "unlisted"
						}
					}
					sid, err := app.store.insertReturningID(
						`INSERT INTO statuses (account_id, uri, content, media_attachments, visibility, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
						remoteID, uri, content, mediaJSON, visibility, time.Now().UTC().Format(time.RFC3339),
					)
					if err == nil {
						if st, err := app.store.GetStatusByID(sid, 0); err == nil {
							app.hub.Broadcast("update", st)
						}
						app.maybeAutoBoost(targetUsername, uname, dom, sid, uri, visibility, inReplyTo)
					}
				}
			}
		}
	} else if typ == "Undo" {
		if obj, ok := act["object"].(map[string]any); ok {
			subType, _ := obj["type"].(string)
			if subType == "Follow" && targetUsername != "" {
				if target, err := app.store.GetAccountByUsername(targetUsername, ""); err == nil {
					_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM follows WHERE target_account_id = ? AND account_id IN (SELECT id FROM accounts WHERE url = ?)`), target.ID, actorURI)
				}
			} else if subType == "Like" {
				if objURI, _ := obj["object"].(string); objURI != "" {
					_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM favourites WHERE status_id IN (SELECT id FROM statuses WHERE uri = ?) AND account_id IN (SELECT id FROM accounts WHERE url = ?)`), objURI, actorURI)
				}
			}
		}
	} else if typ == "Like" {
		if objURI, _ := act["object"].(string); objURI != "" {
			var sid, authorID, remoteID int64
			_ = app.store.db.QueryRow(app.store.rebind(`SELECT id, account_id FROM statuses WHERE uri = ?`), objURI).Scan(&sid, &authorID)
			_ = app.store.db.QueryRow(app.store.rebind(`SELECT id FROM accounts WHERE url = ?`), actorURI).Scan(&remoteID)
			if sid > 0 && remoteID > 0 {
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM favourites WHERE account_id = ? AND status_id = ?`), remoteID, sid)
				_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO favourites (account_id, status_id, created_at) VALUES (?, ?, ?)`), remoteID, sid, time.Now().UTC().Format(time.RFC3339))
				app.store.CreateNotification(authorID, remoteID, "favourite", &sid)
			}
		}
	} else if typ == "Announce" {
		if objURI, _ := act["object"].(string); objURI != "" {
			var sid, authorID, remoteID int64
			_ = app.store.db.QueryRow(app.store.rebind(`SELECT id, account_id FROM statuses WHERE uri = ?`), objURI).Scan(&sid, &authorID)
			_ = app.store.db.QueryRow(app.store.rebind(`SELECT id FROM accounts WHERE url = ?`), actorURI).Scan(&remoteID)
			if sid > 0 && remoteID > 0 {
				_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO reblogs (account_id, status_id, uri, created_at) VALUES (?, ?, ?, ?)`), remoteID, sid, objURI, time.Now().UTC().Format(time.RFC3339))
				app.store.CreateNotification(authorID, remoteID, "reblog", &sid)
			}
		}
	} else if typ == "Delete" {
		if objURI, ok := act["object"].(string); ok && objURI != "" {
			_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM statuses WHERE uri = ?`), objURI)
		} else if objMap, ok := act["object"].(map[string]any); ok {
			if idStr, _ := objMap["id"].(string); idStr != "" {
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM statuses WHERE uri = ?`), idStr)
			}
		}
	} else if typ == "Update" {
		if obj, ok := act["object"].(map[string]any); ok {
			objType, _ := obj["type"].(string)
			objURI, _ := obj["id"].(string)
			if objURI != "" && (objType == "Person" || objType == "Service" || objType == "Organization" || objType == "Application" || objType == "Group") {
				var existingID int64
				_ = app.store.db.QueryRow(app.store.rebind(`SELECT id FROM accounts WHERE url = ?`), objURI).Scan(&existingID)
				if existingID > 0 {
					dispName, _ := obj["name"].(string)
					note, _ := obj["summary"].(string)
					avatar := ""
					if ic, ok := obj["icon"].(map[string]any); ok {
						avatar, _ = ic["url"].(string)
					}
					header := ""
					if im, ok := obj["image"].(map[string]any); ok {
						header, _ = im["url"].(string)
					}
					pubKey := ""
					if pk, ok := obj["publicKey"].(map[string]any); ok {
						pubKey, _ = pk["publicKeyPem"].(string)
					}
					if dispName != "" || note != "" || avatar != "" || header != "" || pubKey != "" {
						_, _ = app.store.db.Exec(app.store.rebind(
							`UPDATE accounts SET display_name = COALESCE(NULLIF(?, ''), display_name), note = ?, avatar = COALESCE(NULLIF(?, ''), avatar), header = COALESCE(NULLIF(?, ''), header), public_key = COALESCE(NULLIF(?, ''), public_key) WHERE id = ?`,
						), dispName, note, avatar, header, pubKey, existingID)
					}
					go app.refreshRemoteActor(objURI, existingID)
				}
			} else if objURI != "" {
				if content, _ := obj["content"].(string); content != "" {
					_, _ = app.store.db.Exec(app.store.rebind(`UPDATE statuses SET content = ? WHERE uri = ?`), content, objURI)
				}
			}
		}
	}
	w.WriteHeader(http.StatusAccepted)
}

func (app *App) handleActor(w http.ResponseWriter, r *http.Request, username string) {
	acc, err := app.store.GetAccountByUsername(username, "")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	actorURL := fmt.Sprintf("https://%s/users/%s", app.cfg.Domain, acc.Username)
	writeAPJSON(w, http.StatusOK, map[string]any{
		"@context": []string{
			"https://www.w3.org/ns/activitystreams",
			"https://w3id.org/security/v1",
		},
		"id":                        actorURL,
		"type":                      "Person",
		"preferredUsername":         acc.Username,
		"name":                      acc.DisplayName,
		"summary":                   acc.Note,
		"url":                       fmt.Sprintf("https://%s/@%s", app.cfg.Domain, acc.Username),
		"inbox":                     actorURL + "/inbox",
		"outbox":                    actorURL + "/outbox",
		"followers":                 actorURL + "/followers",
		"following":                 actorURL + "/following",
		"manuallyApprovesFollowers": false,
		"endpoints": map[string]string{
			"sharedInbox": fmt.Sprintf("https://%s/inbox", app.cfg.Domain),
		},
		"publicKey": map[string]string{
			"id":           actorURL + "#main-key",
			"owner":        actorURL,
			"publicKeyPem": acc.PublicKey,
		},
		"icon": map[string]string{
			"type": "Image",
			"url":  acc.Avatar,
		},
	})
}
