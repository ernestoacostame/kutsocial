package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func verifyBcrypt(plain, hash string) bool {
	hash = strings.TrimSpace(hash)
	if strings.HasPrefix(hash, "$2y$") || strings.HasPrefix(hash, "$2a$") || strings.HasPrefix(hash, "$2b$") {
		return bcrypt.CompareHashAndPassword([]byte("$2a$"+hash[4:]), []byte(plain)) == nil
	}
	return false
}

func (app *App) handleAPI(w http.ResponseWriter, r *http.Request) {
	if app.handleParityAPI(w, r) {
		return
	}
	if app.handleExtendedAPI(w, r) {
		return
	}
	p := r.URL.Path
	switch {
	case p == "/api/health":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": "kutsocial", "driver": app.cfg.DBDriver})

	case p == "/api/v1/instance":
		users, posts := app.store.Counts()
		writeJSON(w, http.StatusOK, map[string]any{
			"uri":               app.cfg.Domain,
			"title":             app.store.GetOption("site_title", app.cfg.SiteTitle),
			"short_description": app.store.GetOption("site_description", "Instancia KutSocial"),
			"version":           "4.2.0 (compatible; KutSocial Go)",
			"registrations":     false,
			"stats": map[string]int{
				"user_count":   users,
				"status_count": posts,
				"domain_count": 1,
			},
		})

	case p == "/api/v2/instance":
		writeJSON(w, http.StatusOK, map[string]any{
			"domain":        app.cfg.Domain,
			"title":         app.store.GetOption("site_title", app.cfg.SiteTitle),
			"version":       "4.2.0 (compatible; KutSocial Go)",
			"registrations": map[string]any{"enabled": false},
		})

	case p == "/api/v1/apps" && r.Method == http.MethodPost:
		params := app.readBodyParams(r)
		cname := params["client_name"]
		if cname == "" {
			cname = "KutSocial App"
		}
		redir := params["redirect_uris"]
		if redir == "" {
			redir = "urn:ietf:wg:oauth:2.0:oob"
		}
		scopes := params["scopes"]
		if scopes == "" {
			scopes = "read write follow"
		}
		cid := randHex(16)
		csec := randHex(24)
		id, _ := app.store.insertReturningID(
			`INSERT INTO oauth_apps (client_name, client_id, client_secret_hash, redirect_uris, scopes, website, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			cname, cid, sha256Hex(csec), redir, scopes, params["website"], time.Now().UTC().Format(time.RFC3339),
		)
		writeJSON(w, http.StatusOK, map[string]any{
			"id":            strconv.FormatInt(id, 10),
			"name":          cname,
			"client_id":     cid,
			"client_secret": csec,
			"redirect_uri":  redir,
		})

	case p == "/oauth/token" && r.Method == http.MethodPost:
		params := app.readBodyParams(r)
		grant := params["grant_type"]
		var acc *Account
		var err error
		if grant == "authorization_code" && params["code"] != "" {
			code := strings.TrimSpace(params["code"])
			codeHash := sha256Hex(code)
			nowUnix := time.Now().Unix()
			var accID int64
			err = app.store.db.QueryRow(app.store.rebind(`SELECT account_id FROM oauth_codes WHERE code_hash = ? AND used_at IS NULL AND expires_at >= ?`), codeHash, nowUnix).Scan(&accID)
			if err == nil {
				acc, err = app.store.GetAccountByID(accID)
				_, _ = app.store.db.Exec(app.store.rebind(`UPDATE oauth_codes SET used_at = ? WHERE code_hash = ?`), nowUnix, codeHash)
			} else {
				err = app.store.db.QueryRow(app.store.rebind(`SELECT account_id FROM oauth_codes WHERE code = ?`), code).Scan(&accID)
				if err == nil {
					acc, err = app.store.GetAccountByID(accID)
					_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM oauth_codes WHERE code = ?`), code)
				}
			}
		} else {
			loginID := strings.TrimSpace(params["username"])
			if strings.HasPrefix(loginID, "@") {
				loginID = strings.SplitN(strings.TrimPrefix(loginID, "@"), "@", 2)[0]
			}
			acc, err = app.store.GetAccountByUsername(loginID, "")
			if err != nil {
				log.Printf("[oauth/token] GetAccountByUsername(%q) error: %v", loginID, err)
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_grant", "error_description": "Usuario o contraseña incorrectos"})
				return
			}
			if !verifyBcrypt(params["password"], acc.PasswordHash) {
				hp := strings.TrimSpace(acc.PasswordHash)
				if len(hp) > 7 {
					hp = hp[:7]
				}
				log.Printf("[oauth/token] password mismatch user=%q hashPrefix=%q hashLen=%d passLen=%d", loginID, hp, len(acc.PasswordHash), len(params["password"]))
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_grant", "error_description": "Usuario o contraseña incorrectos"})
				return
			}
			if strings.TrimSpace(acc.OTPSecret) != "" {
				otp := strings.TrimSpace(r.Header.Get("X-Mastodon-OTP"))
				if otp == "" {
					otp = strings.TrimSpace(params["otp"])
				}
				if otp == "" {
					otp = strings.TrimSpace(params["otp_code"])
				}
				if otp == "" {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "two_factor_required", "error_description": "Autenticación de dos factores requerida"})
					return
				}
				if !verifyTOTP(acc.OTPSecret, otp) {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant", "error_description": "Código 2FA incorrecto o expirado"})
					return
				}
			}
		}
		if err != nil || acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_grant", "error_description": "Código de autorización inválido, usado o expirado"})
			return
		}
		tok := randHex(32)
		expUnix := time.Now().Add(365 * 24 * time.Hour).Unix()
		if _, insErr := app.store.db.Exec(app.store.rebind(`INSERT INTO oauth_tokens (token_hash, client_id, account_id, scopes, expires_at, created_at) VALUES (?, ?, ?, 'read write follow', ?, ?)`),
			sha256Hex(tok), params["client_id"], acc.ID, expUnix, time.Now().UTC().Format(time.RFC3339)); insErr != nil {
			_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO oauth_tokens (token_hash, client_id, account_id, scopes, created_at) VALUES (?, ?, ?, 'read write follow', ?)`),
				sha256Hex(tok), params["client_id"], acc.ID, time.Now().UTC().Format(time.RFC3339))
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"access_token": tok,
			"token_type":   "Bearer",
			"scope":        "read write follow",
			"created_at":   time.Now().Unix(),
		})

	case p == "/api/v1/bookmarks":
		acc := app.currentAPIAccount(r)
		if acc == nil {
			writeJSON(w, http.StatusOK, []any{})
			return
		}
		rows, _ := app.store.db.Query(app.store.rebind(`SELECT status_id FROM bookmarks WHERE account_id = ? ORDER BY created_at DESC LIMIT 40`), acc.ID)
		var out []Status
		if rows != nil {
			defer rows.Close()
			for rows.Next() {
				var sid int64
				if rows.Scan(&sid) == nil {
					if st, err := app.store.GetStatusByID(sid, acc.ID); err == nil {
						out = append(out, *st)
					}
				}
			}
		}
		if out == nil {
			out = []Status{}
		}
		writeJSON(w, http.StatusOK, out)

	case p == "/api/v1/favourites":
		acc := app.currentAPIAccount(r)
		if acc == nil {
			writeJSON(w, http.StatusOK, []any{})
			return
		}
		rows, _ := app.store.db.Query(app.store.rebind(`SELECT status_id FROM favourites WHERE account_id = ? ORDER BY created_at DESC LIMIT 40`), acc.ID)
		var out []Status
		if rows != nil {
			defer rows.Close()
			for rows.Next() {
				var sid int64
				if rows.Scan(&sid) == nil {
					if st, err := app.store.GetStatusByID(sid, acc.ID); err == nil {
						out = append(out, *st)
					}
				}
			}
		}
		if out == nil {
			out = []Status{}
		}
		writeJSON(w, http.StatusOK, out)

	case p == "/api/v1/custom_emojis" || p == "/api/v1/conversations":
		writeJSON(w, http.StatusOK, []any{})

	case p == "/api/v1/accounts/relationships" || p == "/api/v1/relationships":
		viewer := app.currentAPIAccount(r)
		ids := append([]string{}, r.URL.Query()["id[]"]...)
		ids = append(ids, r.URL.Query()["id"]...)
		out := make([]map[string]any, 0, len(ids))
		for _, rawID := range ids {
			rawID = strings.TrimSpace(rawID)
			if rawID == "" {
				continue
			}
			tid, _ := strconv.ParseInt(rawID, 10, 64)
			var following, followedBy, muting, blocking bool
			if viewer != nil && tid > 0 {
				var cnt int
				_ = app.store.db.QueryRow(app.store.rebind(`SELECT COUNT(*) FROM follows WHERE account_id = ? AND target_account_id = ?`), viewer.ID, tid).Scan(&cnt)
				following = cnt > 0
				cnt = 0
				_ = app.store.db.QueryRow(app.store.rebind(`SELECT COUNT(*) FROM follows WHERE account_id = ? AND target_account_id = ?`), tid, viewer.ID).Scan(&cnt)
				followedBy = cnt > 0
				cnt = 0
				_ = app.store.db.QueryRow(app.store.rebind(`SELECT COUNT(*) FROM user_mutes WHERE account_id = ? AND target_account_id = ?`), viewer.ID, tid).Scan(&cnt)
				muting = cnt > 0
				cnt = 0
				_ = app.store.db.QueryRow(app.store.rebind(`SELECT COUNT(*) FROM user_blocks WHERE account_id = ? AND target_account_id = ?`), viewer.ID, tid).Scan(&cnt)
				blocking = cnt > 0
			}
			out = append(out, map[string]any{
				"id":                   rawID,
				"following":            following,
				"showing_reblogs":      true,
				"notifying":            false,
				"followed_by":          followedBy,
				"blocking":             blocking,
				"blocked_by":           false,
				"muting":               muting,
				"muting_notifications": muting,
				"requested":            false,
				"domain_blocking":      false,
				"endorsed":             false,
				"note":                 "",
			})
		}
		writeJSON(w, http.StatusOK, out)

	case p == "/api/v1/markers":
		writeJSON(w, http.StatusOK, map[string]any{})

	case p == "/api/v1/preferences":
		writeJSON(w, http.StatusOK, map[string]any{
			"posting:default:visibility": "public",
			"posting:default:sensitive":  false,
			"posting:default:language":   "es",
		})

	case p == "/api/v1/accounts/lookup":
		acct := strings.TrimPrefix(r.URL.Query().Get("acct"), "@")
		var acc *Account
		var err error
		if strings.Contains(acct, "@") {
			parts := strings.SplitN(acct, "@", 2)
			if strings.EqualFold(parts[1], app.cfg.Domain) {
				acc, err = app.store.GetAccountByUsername(parts[0], "")
			} else if r.URL.Query().Get("skip_webfinger") != "true" {
				acc, err = app.resolveRemoteActor(acct)
			} else {
				acc, err = app.store.GetAccountByUsername(parts[0], parts[1])
			}
		} else {
			acc, err = app.store.GetAccountByUsername(acct, "")
		}
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Record not found"})
			return
		}
		writeJSON(w, http.StatusOK, acc)

	case p == "/api/v1/accounts/verify_credentials":
		acc := app.currentAPIAccount(r)
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "The access token is invalid"})
			return
		}
		writeJSON(w, http.StatusOK, acc)

	case p == "/api/v1/timelines/public" || p == "/api/v1/timelines/home":
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		localOnly := r.URL.Query().Get("local") == "true"
		viewer := app.currentAPIAccount(r)
		var viewerID int64
		if viewer != nil {
			viewerID = viewer.ID
		}
		items, err := app.store.GetTimeline(localOnly, 0, limit)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		for i := range items {
			app.store.HydrateStatus(viewerID, &items[i])
		}
		writeJSON(w, http.StatusOK, items)

	case p == "/api/v1/statuses" || p == "/api/v2/statuses":
		if r.Method == http.MethodPost {
			acc := app.currentAPIAccount(r)
			if acc == nil {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "The access token is invalid"})
				return
			}
			params := app.readBodyParams(r)
			statusText := params["status"]
			vis := params["visibility"]
			if vis == "" {
				vis = "public"
			}
			if strings.TrimSpace(statusText) == "" {
				writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "status cannot be empty"})
				return
			}
			st, err := app.store.CreateStatus(acc.ID, statusText, vis)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			if rid, err := strconv.ParseInt(params["in_reply_to_id"], 10, 64); err == nil && rid > 0 {
				_, _ = app.store.db.Exec(app.store.rebind(`UPDATE statuses SET in_reply_to_id = ? WHERE id = ?`), rid, st.ID)
			}
			if cw := params["spoiler_text"]; cw != "" {
				_, _ = app.store.db.Exec(app.store.rebind(`UPDATE statuses SET spoiler_text = ?, sensitive = ? WHERE id = ?`), cw, 1, st.ID)
			}
			for _, m := range reHashtag.FindAllStringSubmatch(statusText, -1) {
				tag := strings.ToLower(m[1])
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM status_hashtags WHERE status_id = ? AND hashtag = ?`), st.ID, tag)
				_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO status_hashtags (status_id, hashtag) VALUES (?, ?)`), st.ID, tag)
			}
			app.enqueueStatusCreateJobs(acc, st)
			app.hub.Broadcast("update", st)
			writeJSON(w, http.StatusOK, st)
			return
		}
		items, _ := app.store.GetTimeline(false, 0, 20)
		writeJSON(w, http.StatusOK, items)

	case p == "/api/v1/search" || p == "/api/v2/search":
		qRaw := strings.TrimSpace(r.URL.Query().Get("q"))
		q := strings.ToLower(qRaw)
		var matchedAccs []*Account
		if strings.Contains(strings.TrimPrefix(qRaw, "@"), "@") && r.URL.Query().Get("resolve") == "true" {
			if ra, err := app.resolveRemoteActor(qRaw); err == nil {
				matchedAccs = append(matchedAccs, ra)
			}
		}
		if q != "" {
			arows, _ := app.store.db.Query(app.store.rebind(`SELECT id FROM accounts WHERE LOWER(username) LIKE ? OR LOWER(display_name) LIKE ? LIMIT 15`), "%"+strings.TrimPrefix(q, "@")+"%", "%"+q+"%")
			if arows != nil {
				defer arows.Close()
				for arows.Next() {
					var aid int64
					if arows.Scan(&aid) == nil {
						if a, err := app.store.GetAccountByID(aid); err == nil {
							matchedAccs = append(matchedAccs, a)
						}
					}
				}
			}
		}
		if matchedAccs == nil {
			matchedAccs = []*Account{}
		}
		all, _ := app.store.GetTimeline(false, 0, 100)
		var matched []Status
		for _, st := range all {
			if q == "" || strings.Contains(strings.ToLower(st.Content), q) {
				matched = append(matched, st)
			}
		}
		if matched == nil {
			matched = []Status{}
		}
		var matchedTags []map[string]any
		if q != "" {
			trows, _ := app.store.db.Query(app.store.rebind(`SELECT DISTINCT hashtag FROM status_hashtags WHERE hashtag LIKE ? LIMIT 10`), "%"+strings.TrimPrefix(q, "#")+"%")
			if trows != nil {
				defer trows.Close()
				for trows.Next() {
					var tg string
					if trows.Scan(&tg) == nil {
						matchedTags = append(matchedTags, map[string]any{"name": tg, "url": fmt.Sprintf("https://%s/tag_%s", app.cfg.Domain, tg)})
					}
				}
			}
		}
		if matchedTags == nil {
			matchedTags = []map[string]any{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"accounts": matchedAccs,
			"statuses": matched,
			"hashtags": matchedTags,
		})

	case p == "/api/v1/streaming" || strings.HasPrefix(p, "/api/v1/streaming/"):
		app.hub.ServeSSE(w, r)

	case strings.HasPrefix(p, "/api/v1/statuses/"):
		rest := strings.TrimPrefix(p, "/api/v1/statuses/")
		segs := strings.Split(strings.Trim(rest, "/"), "/")
		stID, _ := strconv.ParseInt(segs[0], 10, 64)
		viewer := app.currentAPIAccount(r)
		var viewerID int64
		if viewer != nil {
			viewerID = viewer.ID
		}
		if len(segs) == 2 && segs[1] == "context" {
			rows, _ := app.store.db.Query(app.store.rebind(`SELECT id FROM statuses WHERE in_reply_to_id = ? ORDER BY id ASC`), stID)
			var desc []Status
			if rows != nil {
				defer rows.Close()
				for rows.Next() {
					var cid int64
					if rows.Scan(&cid) == nil {
						if cs, err := app.store.GetStatusByID(cid, viewerID); err == nil {
							desc = append(desc, *cs)
						}
					}
				}
			}
			if desc == nil {
				desc = []Status{}
			}
			writeJSON(w, http.StatusOK, map[string]any{"ancestors": []any{}, "descendants": desc})
			return
		}
		if len(segs) == 2 && (segs[1] == "favourite" || segs[1] == "unfavourite" || segs[1] == "bookmark" || segs[1] == "unbookmark" || segs[1] == "reblog" || segs[1] == "unreblog") && r.Method == http.MethodPost {
			if viewer == nil {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
				return
			}
			now := time.Now().UTC().Format(time.RFC3339)
			switch segs[1] {
			case "favourite":
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM favourites WHERE account_id = ? AND status_id = ?`), viewer.ID, stID)
				_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO favourites (account_id, status_id, created_at) VALUES (?, ?, ?)`), viewer.ID, stID, now)
				if st, err := app.store.GetStatusByID(stID, viewer.ID); err == nil {
					app.store.CreateNotification(st.Account.ID, viewer.ID, "favourite", &stID)
					if st.Account.Domain != "" {
						app.enqueueStatusInteractionJob(viewer, st, "Like", false)
					}
				}
			case "unfavourite":
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM favourites WHERE account_id = ? AND status_id = ?`), viewer.ID, stID)
				if st, err := app.store.GetStatusByID(stID, viewer.ID); err == nil && st.Account.Domain != "" {
					app.enqueueStatusInteractionJob(viewer, st, "Like", true)
				}
			case "bookmark":
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM bookmarks WHERE account_id = ? AND status_id = ?`), viewer.ID, stID)
				_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO bookmarks (account_id, status_id, created_at) VALUES (?, ?, ?)`), viewer.ID, stID, now)
			case "unbookmark":
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM bookmarks WHERE account_id = ? AND status_id = ?`), viewer.ID, stID)
			case "reblog":
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM reblogs WHERE account_id = ? AND status_id = ?`), viewer.ID, stID)
				_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO reblogs (account_id, status_id, uri, created_at) VALUES (?, ?, ?, ?)`), viewer.ID, stID, fmt.Sprintf("https://%s/users/%s/reblogs/%d", app.cfg.Domain, viewer.Username, stID), now)
				if st, err := app.store.GetStatusByID(stID, viewer.ID); err == nil {
					app.store.CreateNotification(st.Account.ID, viewer.ID, "reblog", &stID)
					if st.Account.Domain != "" {
						app.enqueueStatusInteractionJob(viewer, st, "Announce", false)
					}
				}
			case "unreblog":
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM reblogs WHERE account_id = ? AND status_id = ?`), viewer.ID, stID)
				if st, err := app.store.GetStatusByID(stID, viewer.ID); err == nil && st.Account.Domain != "" {
					app.enqueueStatusInteractionJob(viewer, st, "Announce", true)
				}
			}
			if st, err := app.store.GetStatusByID(stID, viewer.ID); err == nil {
				writeJSON(w, http.StatusOK, st)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"id": strconv.FormatInt(stID, 10), "ok": true})
			return
		}
		if r.Method == http.MethodPut {
			if viewer == nil {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
				return
			}
			params := app.readBodyParams(r)
			_, _ = app.store.db.Exec(app.store.rebind(`UPDATE statuses SET content = ?, edited_at = ? WHERE id = ? AND account_id = ?`),
				params["status"], time.Now().UTC().Format(time.RFC3339), stID, viewer.ID)
			if st, err := app.store.GetStatusByID(stID, viewer.ID); err == nil {
				writeJSON(w, http.StatusOK, st)
				return
			}
		}
		if r.Method == http.MethodDelete {
			if viewer == nil {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
				return
			}
			var delURI string
			_ = app.store.db.QueryRow(app.store.rebind(`SELECT uri FROM statuses WHERE id = ? AND account_id = ?`), stID, viewer.ID).Scan(&delURI)
			_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM statuses WHERE id = ? AND account_id = ?`), stID, viewer.ID)
			if delURI != "" {
				app.enqueueStatusDeleteJob(viewer, delURI)
			}
			app.hub.Broadcast("delete", strconv.FormatInt(stID, 10))
			writeJSON(w, http.StatusOK, map[string]any{"id": strconv.FormatInt(stID, 10)})
			return
		}
		if st, err := app.store.GetStatusByID(stID, viewerID); err == nil {
			writeJSON(w, http.StatusOK, st)
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Status not found"})

	case strings.HasPrefix(p, "/api/v1/accounts/"):
		rest := strings.TrimPrefix(p, "/api/v1/accounts/")
		segs := strings.Split(strings.Trim(rest, "/"), "/")
		accID, _ := strconv.ParseInt(segs[0], 10, 64)
		viewer := app.currentAPIAccount(r)
		if len(segs) == 2 && segs[1] == "statuses" {
			items, _ := app.store.GetTimeline(false, accID, 40)
			writeJSON(w, http.StatusOK, items)
			return
		}
		if len(segs) == 2 && (segs[1] == "follow" || segs[1] == "unfollow") && r.Method == http.MethodPost {
			if viewer == nil {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
				return
			}
			isFollow := segs[1] == "follow"
			if isFollow {
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM follows WHERE account_id = ? AND target_account_id = ?`), viewer.ID, accID)
				_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO follows (account_id, target_account_id, state, created_at) VALUES (?, ?, 'accepted', ?)`), viewer.ID, accID, time.Now().UTC().Format(time.RFC3339))
				app.store.CreateNotification(accID, viewer.ID, "follow", nil)
			} else {
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM follows WHERE account_id = ? AND target_account_id = ?`), viewer.ID, accID)
			}
			if targetAcc, err := app.store.GetAccountByID(accID); err == nil && targetAcc.Domain != "" {
				app.enqueueFollowRemote(viewer, targetAcc, !isFollow)
			}
			writeJSON(w, http.StatusOK, map[string]any{"id": strconv.FormatInt(accID, 10), "following": isFollow, "followed_by": false})
			return
		}
		if len(segs) == 2 && (segs[1] == "mute" || segs[1] == "unmute" || segs[1] == "block" || segs[1] == "unblock") && r.Method == http.MethodPost {
			if viewer == nil {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
				return
			}
			tbl := "user_mutes"
			if strings.Contains(segs[1], "block") {
				tbl = "user_blocks"
			}
			if segs[1] == "mute" || segs[1] == "block" {
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM `+tbl+` WHERE account_id = ? AND target_account_id = ?`), viewer.ID, accID)
				_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO `+tbl+` (account_id, target_account_id, created_at) VALUES (?, ?, ?)`), viewer.ID, accID, time.Now().UTC().Format(time.RFC3339))
			} else {
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM `+tbl+` WHERE account_id = ? AND target_account_id = ?`), viewer.ID, accID)
			}
			writeJSON(w, http.StatusOK, map[string]any{"id": strconv.FormatInt(accID, 10)})
			return
		}
		target, err := app.store.GetAccountByID(accID)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Account not found"})
			return
		}
		writeJSON(w, http.StatusOK, target)

	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Endpoint not found"})
	}
}
