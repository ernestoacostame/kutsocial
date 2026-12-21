package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	reHashtag = regexp.MustCompile(`(?i)#([a-z0-9_áéíóúñü]+)`)
	reMention = regexp.MustCompile(`@([a-z0-9_.-]+)(?:@([a-z0-9.-]+))?`)
)

func generateRSAKeyPair() (pubPEM, privPEM string, err error) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", err
	}
	privBytes := x509.MarshalPKCS1PrivateKey(priv)
	privPEM = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: privBytes}))
	pubBytes, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		return "", "", err
	}
	pubPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubBytes}))
	return pubPEM, privPEM, nil
}

func (app *App) extractBearer(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); auth != "" {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	if q := r.URL.Query().Get("access_token"); q != "" {
		return q
	}
	if c, err := r.Cookie("kutsocial_token"); err == nil && c.Value != "" {
		return c.Value
	}
	return ""
}

func (app *App) currentAPIAccount(r *http.Request) *Account {
	tok := app.extractBearer(r)
	if tok != "" {
		if acc, err := app.store.GetAccountByToken(tok); err == nil {
			return acc
		}
	}
	if u := app.currentAdminUser(r); u != "" {
		if acc, err := app.store.GetAccountByUsername(u, ""); err == nil {
			return acc
		}
	}
	return nil
}

func (app *App) readBodyParams(r *http.Request) map[string]string {
	out := map[string]string{}
	ct := r.Header.Get("Content-Type")
	if strings.Contains(ct, "application/json") {
		var m map[string]any
		if json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&m) == nil {
			for k, v := range m {
				out[k] = fmt.Sprint(v)
			}
		}
		return out
	}
	if strings.Contains(ct, "multipart/form-data") {
		_ = r.ParseMultipartForm(32 << 20)
	} else {
		_ = r.ParseForm()
	}
	for k, vals := range r.Form {
		if len(vals) > 0 {
			out[k] = vals[0]
		}
	}
	return out
}

func (s *Store) HydrateStatuses(viewerID int64, items []Status) {
	if len(items) == 0 {
		return
	}
	if len(items) == 1 {
		s.HydrateStatus(viewerID, &items[0])
		return
	}
	idxByID := make(map[int64]int, len(items))
	args := make([]any, len(items))
	phs := make([]string, len(items))
	for i := range items {
		idxByID[items[i].ID] = i
		args[i] = items[i].ID
		phs[i] = "?"
		if items[i].MediaAttachments == nil {
			items[i].MediaAttachments = []any{}
		}
		if items[i].Mentions == nil {
			items[i].Mentions = []any{}
		}
		if items[i].Tags == nil {
			items[i].Tags = []any{}
		}
	}
	inClause := strings.Join(phs, ",")

	countInto := func(q string, apply func(*Status, int)) {
		rows, err := s.db.Query(s.rebind(q), args...)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var sid int64
			var cnt int
			if rows.Scan(&sid, &cnt) == nil {
				if idx, ok := idxByID[sid]; ok {
					apply(&items[idx], cnt)
				}
			}
		}
	}

	countInto(`SELECT status_id, COUNT(*) FROM reblogs WHERE status_id IN (`+inClause+`) GROUP BY status_id`, func(st *Status, c int) { st.ReblogsCount = c })
	countInto(`SELECT status_id, COUNT(*) FROM favourites WHERE status_id IN (`+inClause+`) GROUP BY status_id`, func(st *Status, c int) { st.FavouritesCount = c })
	countInto(`SELECT in_reply_to_id, COUNT(*) FROM statuses WHERE in_reply_to_id IN (`+inClause+`) GROUP BY in_reply_to_id`, func(st *Status, c int) { st.RepliesCount = c })

	if viewerID > 0 {
		vArgs := make([]any, 0, len(args)+1)
		vArgs = append(vArgs, viewerID)
		vArgs = append(vArgs, args...)
		flagInto := func(q string, apply func(*Status)) {
			rows, err := s.db.Query(s.rebind(q), vArgs...)
			if err != nil {
				return
			}
			defer rows.Close()
			for rows.Next() {
				var sid int64
				if rows.Scan(&sid) == nil {
					if idx, ok := idxByID[sid]; ok {
						apply(&items[idx])
					}
				}
			}
		}
		flagInto(`SELECT status_id FROM favourites WHERE account_id = ? AND status_id IN (`+inClause+`)`, func(st *Status) { st.Favourited = true })
		flagInto(`SELECT status_id FROM bookmarks WHERE account_id = ? AND status_id IN (`+inClause+`)`, func(st *Status) { st.Bookmarked = true })
		flagInto(`SELECT status_id FROM reblogs WHERE account_id = ? AND status_id IN (`+inClause+`)`, func(st *Status) { st.Reblogged = true })
	}
}

func (s *Store) HydrateStatus(viewerID int64, st *Status) {
	if st == nil {
		return
	}
	_ = s.db.QueryRow(s.rebind(`SELECT COUNT(*) FROM reblogs WHERE status_id = ?`), st.ID).Scan(&st.ReblogsCount)
	_ = s.db.QueryRow(s.rebind(`SELECT COUNT(*) FROM favourites WHERE status_id = ?`), st.ID).Scan(&st.FavouritesCount)
	_ = s.db.QueryRow(s.rebind(`SELECT COUNT(*) FROM statuses WHERE in_reply_to_id = ?`), st.ID).Scan(&st.RepliesCount)
	if viewerID > 0 {
		var c int
		_ = s.db.QueryRow(s.rebind(`SELECT COUNT(*) FROM favourites WHERE account_id = ? AND status_id = ?`), viewerID, st.ID).Scan(&c)
		st.Favourited = c > 0
		c = 0
		_ = s.db.QueryRow(s.rebind(`SELECT COUNT(*) FROM bookmarks WHERE account_id = ? AND status_id = ?`), viewerID, st.ID).Scan(&c)
		st.Bookmarked = c > 0
		c = 0
		_ = s.db.QueryRow(s.rebind(`SELECT COUNT(*) FROM reblogs WHERE account_id = ? AND status_id = ?`), viewerID, st.ID).Scan(&c)
		st.Reblogged = c > 0
	}
	if st.MediaAttachments == nil {
		st.MediaAttachments = []any{}
	}
	if st.Mentions == nil {
		st.Mentions = []any{}
	}
	if st.Tags == nil {
		st.Tags = []any{}
	}
}

func (s *Store) GetStatusByID(id int64, viewerID int64) (*Status, error) {
	row := s.db.QueryRow(s.rebind(`
		SELECT st.id, st.uri, st.content, st.visibility, st.created_at, COALESCE(st.spoiler_text,''), COALESCE(st.sensitive,0), st.in_reply_to_id, COALESCE(st.media_attachments,'[]'),
		       a.id, a.username, COALESCE(a.domain,''), COALESCE(a.display_name,a.username), COALESCE(a.note,''), COALESCE(a.avatar,''), COALESCE(a.header,''), a.created_at
		FROM statuses st
		JOIN accounts a ON a.id = st.account_id
		WHERE st.id = ?
	`), id)
	var st Status
	var a Account
	var stCreatedNull, aCreatedNull sql.NullString
	var sens int
	var replyID sql.NullInt64
	var mediaRaw string
	if err := row.Scan(&st.ID, &st.URI, &st.Content, &st.Visibility, &stCreatedNull, &st.SpoilerText, &sens, &replyID, &mediaRaw,
		&a.ID, &a.Username, &a.Domain, &a.DisplayName, &a.Note, &a.Avatar, &a.Header, &aCreatedNull); err != nil {
		return nil, err
	}
	st.CreatedAt = stCreatedNull.String
	a.CreatedAt = aCreatedNull.String
	s.formatAccount(&a)
	st.Account = a
	st.Sensitive = sens == 1
	st.URL = fmt.Sprintf("https://%s/@%s/%d", s.domain, a.Username, st.ID)
	if replyID.Valid {
		rs := strconv.FormatInt(replyID.Int64, 10)
		st.InReplyToID = &rs
	}
	_ = json.Unmarshal([]byte(mediaRaw), &st.MediaAttachments)
	s.HydrateStatus(viewerID, &st)
	return &st, nil
}

func (s *Store) CreateNotification(accID, fromID int64, kind string, statusID *int64) {
	if accID == 0 || fromID == 0 || accID == fromID {
		return
	}
	_, _ = s.db.Exec(s.rebind(`INSERT INTO notifications (account_id, from_account_id, type, status_id, created_at) VALUES (?, ?, ?, ?, ?)`),
		accID, fromID, kind, statusID, time.Now().UTC().Format(time.RFC3339))
}

func (s *Store) EnqueueJob(activityType, inboxURL string, payload any) {
	if inboxURL == "" {
		return
	}
	b, _ := json.Marshal(payload)
	_, _ = s.db.Exec(s.rebind(`INSERT INTO jobs (activity_type, inbox_url, payload, status, created_at) VALUES (?, ?, ?, 'pending', ?)`),
		activityType, inboxURL, string(b), time.Now().UTC().Format(time.RFC3339))
}

func (app *App) handleExtendedAPI(w http.ResponseWriter, r *http.Request) bool {
	p := r.URL.Path
	acc := app.currentAPIAccount(r)

	switch {
	case p == "/api/v1/instance/peers":
		rows, err := app.store.db.Query(`SELECT DISTINCT domain FROM accounts WHERE domain IS NOT NULL AND domain != ''`)
		var peers []string
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var d string
				if rows.Scan(&d) == nil && d != "" {
					peers = append(peers, d)
				}
			}
		}
		if peers == nil {
			peers = []string{}
		}
		writeJSON(w, http.StatusOK, peers)
		return true

	case p == "/api/v1/trends/tags":
		rows, err := app.store.db.Query(`SELECT hashtag, COUNT(*) as cnt FROM status_hashtags GROUP BY hashtag ORDER BY cnt DESC LIMIT 10`)
		var out []map[string]any
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var tag string
				var cnt int
				if rows.Scan(&tag, &cnt) == nil {
					out = append(out, map[string]any{
						"name":    tag,
						"url":     fmt.Sprintf("https://%s/tag_%s", app.cfg.Domain, tag),
						"history": []map[string]string{{"day": strconv.FormatInt(time.Now().Unix(), 10), "uses": strconv.Itoa(cnt), "accounts": "1"}},
					})
				}
			}
		}
		if out == nil {
			out = []map[string]any{}
		}
		writeJSON(w, http.StatusOK, out)
		return true

	case p == "/api/v1/trends/statuses":
		items, _ := app.store.GetTimeline(false, 0, 20)
		writeJSON(w, http.StatusOK, items)
		return true

	case p == "/api/v1/trends/links":
		writeJSON(w, http.StatusOK, []any{})
		return true

	case p == "/api/v1/directory":
		rows, err := app.store.db.Query(`SELECT id FROM accounts WHERE (domain IS NULL OR domain = '') AND discoverable = 1 ORDER BY id DESC LIMIT 40`)
		var out []*Account
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var id int64
				if rows.Scan(&id) == nil {
					if a, err := app.store.GetAccountByID(id); err == nil {
						out = append(out, a)
					}
				}
			}
		}
		if out == nil {
			out = []*Account{}
		}
		writeJSON(w, http.StatusOK, out)
		return true

	case p == "/oauth/authorize":
		if r.Method == http.MethodGet {
			q := r.URL.Query()
			cid := q.Get("client_id")
			redir := q.Get("redirect_uri")
			scope := q.Get("scope")
			state := q.Get("state")
			if acc == nil {
				http.Redirect(w, r, "/admin/login?redirect="+r.URL.RequestURI(), http.StatusSeeOther)
				return true
			}
			code := randHex(24)
			expUnix := time.Now().Add(10 * time.Minute).Unix()
			if _, insErr := app.store.db.Exec(app.store.rebind(`INSERT INTO oauth_codes (code_hash, client_id, account_id, redirect_uri, scopes, expires_at) VALUES (?, ?, ?, ?, ?, ?)`),
				sha256Hex(code), cid, acc.ID, redir, scope, expUnix); insErr != nil {
				exp := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)
				_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO oauth_codes (code, client_id, account_id, redirect_uri, scopes, expires_at) VALUES (?, ?, ?, ?, ?, ?)`),
					code, cid, acc.ID, redir, scope, exp)
			}
			if redir == "" || redir == "urn:ietf:wg:oauth:2.0:oob" {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = fmt.Fprintf(w, "<html><body style='font-family:sans-serif;padding:2rem'><h2>Authorization Code</h2><code>%s</code></body></html>", code)
				return true
			}
			sep := "?"
			if strings.Contains(redir, "?") {
				sep = "&"
			}
			loc := redir + sep + "code=" + code
			if state != "" {
				loc += "&state=" + state
			}
			http.Redirect(w, r, loc, http.StatusFound)
			return true
		}

	case p == "/oauth/revoke" && r.Method == http.MethodPost:
		params := app.readBodyParams(r)
		if tok := params["token"]; tok != "" {
			_, _ = app.store.db.Exec(app.store.rebind(`UPDATE oauth_tokens SET revoked_at = ? WHERE token_hash = ?`),
				time.Now().UTC().Format(time.RFC3339), sha256Hex(tok))
		}
		writeJSON(w, http.StatusOK, map[string]any{})
		return true

	case p == "/api/v1/profile" || p == "/api/v1/accounts/update_credentials":
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return true
		}
		if r.Method == http.MethodGet {
			writeJSON(w, http.StatusOK, acc)
			return true
		}
		params := app.readBodyParams(r)
		if dn, ok := params["display_name"]; ok {
			acc.DisplayName = dn
		}
		if note, ok := params["note"]; ok {
			acc.Note = note
		}
		if flds, ok := params["fields_attributes"]; ok {
			acc.FieldsJSON = flds
		}
		_, _ = app.store.db.Exec(app.store.rebind(`UPDATE accounts SET display_name = ?, note = ?, fields = ? WHERE id = ?`),
			acc.DisplayName, acc.Note, acc.FieldsJSON, acc.ID)
		updated, _ := app.store.GetAccountByID(acc.ID)
		writeJSON(w, http.StatusOK, updated)
		return true

	case p == "/api/v1/media" || p == "/api/v2/media":
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return true
		}
		_ = r.ParseMultipartForm(64 << 20)
		f, hdr, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "file required"})
			return true
		}
		defer f.Close()
		ym := time.Now().Format("2006/01")
		dir := filepath.Join(app.cfg.DataDir, "data", "uploads", ym)
		_ = os.MkdirAll(dir, 0o755)
		ext := strings.ToLower(filepath.Ext(hdr.Filename))
		fname := randHex(12) + ext
		dstPath := filepath.Join(dir, fname)
		out, err := os.Create(dstPath)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return true
		}
		_, _ = io.Copy(out, io.LimitReader(f, 64<<20))
		_ = out.Close()
		mediaType := "image"
		if ext == ".mp4" || ext == ".webm" || ext == ".mov" || ext == ".avi" || ext == ".mkv" || ext == ".m4v" {
			mediaType = "video"
			if ff, err := exec.LookPath("ffmpeg"); err == nil {
				mp4Name := strings.TrimSuffix(fname, ext) + ".mp4"
				mp4Path := filepath.Join(dir, mp4Name)
				if mp4Path == dstPath {
					mp4Path = filepath.Join(dir, "tr_"+mp4Name)
					mp4Name = "tr_" + mp4Name
				}
				cmd := exec.Command(ff, "-y", "-i", dstPath, "-c:v", "libx264", "-preset", "fast", "-crf", "23", "-c:a", "aac", "-movflags", "+faststart", mp4Path)
				if cmd.Run() == nil {
					_ = os.Remove(dstPath)
					fname = mp4Name
				}
			}
		} else if ext == ".mp3" || ext == ".ogg" || ext == ".wav" {
			mediaType = "audio"
		}
		relURL := fmt.Sprintf("https://%s/data/uploads/%s/%s", app.cfg.Domain, ym, fname)
		writeJSON(w, http.StatusOK, map[string]any{
			"id":          randHex(8),
			"type":        mediaType,
			"url":         relURL,
			"preview_url": relURL,
			"description": r.FormValue("description"),
		})
		return true

	case strings.HasPrefix(p, "/api/v1/polls/"):
		rest := strings.TrimPrefix(p, "/api/v1/polls/")
		segs := strings.Split(strings.Trim(rest, "/"), "/")
		pollID, _ := strconv.ParseInt(segs[0], 10, 64)
		if len(segs) == 2 && segs[1] == "votes" && r.Method == http.MethodPost {
			if acc == nil {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
				return true
			}
			var body struct {
				Choices []int `json:"choices"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			for _, ch := range body.Choices {
				_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO poll_votes (poll_id, account_id, choice, created_at) VALUES (?, ?, ?, ?)`),
					pollID, acc.ID, ch, time.Now().UTC().Format(time.RFC3339))
			}
			_, _ = app.store.db.Exec(app.store.rebind(`UPDATE polls SET votes_count = votes_count + ?, voters_count = voters_count + 1 WHERE id = ?`), len(body.Choices), pollID)
		}
		var optsRaw string
		var expNull sql.NullString
		var mult, vc, vtc int
		if err := app.store.db.QueryRow(app.store.rebind(`SELECT options, multiple, expires_at, votes_count, voters_count FROM polls WHERE id = ?`), pollID).
			Scan(&optsRaw, &mult, &expNull, &vc, &vtc); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Poll not found"})
			return true
		}
		exp := expNull.String
		var opts []any
		_ = json.Unmarshal([]byte(optsRaw), &opts)
		writeJSON(w, http.StatusOK, map[string]any{
			"id":           strconv.FormatInt(pollID, 10),
			"expires_at":   exp,
			"expired":      false,
			"multiple":     mult == 1,
			"votes_count":  vc,
			"voters_count": vtc,
			"options":      opts,
		})
		return true

	case p == "/api/v1/lists" || strings.HasPrefix(p, "/api/v1/lists/"):
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return true
		}
		if p == "/api/v1/lists" {
			if r.Method == http.MethodPost {
				params := app.readBodyParams(r)
				id, _ := app.store.insertReturningID(`INSERT INTO lists (account_id, title, replies_policy, created_at) VALUES (?, ?, ?, ?)`,
					acc.ID, params["title"], "list", time.Now().UTC().Format(time.RFC3339))
				writeJSON(w, http.StatusOK, map[string]any{"id": strconv.FormatInt(id, 10), "title": params["title"], "replies_policy": "list"})
				return true
			}
			rows, _ := app.store.db.Query(app.store.rebind(`SELECT id, title, COALESCE(replies_policy,'list') FROM lists WHERE account_id = ? ORDER BY id DESC`), acc.ID)
			var out []map[string]any
			if rows != nil {
				defer rows.Close()
				for rows.Next() {
					var id int64
					var title, rp string
					if rows.Scan(&id, &title, &rp) == nil {
						out = append(out, map[string]any{"id": strconv.FormatInt(id, 10), "title": title, "replies_policy": rp})
					}
				}
			}
			if out == nil {
				out = []map[string]any{}
			}
			writeJSON(w, http.StatusOK, out)
			return true
		}
		rest := strings.TrimPrefix(p, "/api/v1/lists/")
		segs := strings.Split(strings.Trim(rest, "/"), "/")
		lid, _ := strconv.ParseInt(segs[0], 10, 64)
		if len(segs) == 1 && r.Method == http.MethodDelete {
			_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM lists WHERE id = ? AND account_id = ?`), lid, acc.ID)
			writeJSON(w, http.StatusOK, map[string]any{})
			return true
		}
		if len(segs) == 2 && segs[1] == "accounts" {
			if r.Method == http.MethodGet {
				rows, _ := app.store.db.Query(app.store.rebind(`SELECT account_id FROM list_accounts WHERE list_id = ?`), lid)
				var accs []*Account
				if rows != nil {
					defer rows.Close()
					for rows.Next() {
						var aid int64
						if rows.Scan(&aid) == nil {
							if a, err := app.store.GetAccountByID(aid); err == nil {
								accs = append(accs, a)
							}
						}
					}
				}
				if accs == nil {
					accs = []*Account{}
				}
				writeJSON(w, http.StatusOK, accs)
				return true
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": segs[0]})
		return true

	case p == "/api/v1/collections" || strings.HasPrefix(p, "/api/v1/collections/"):
		if acc == nil {
			writeJSON(w, http.StatusOK, []any{})
			return true
		}
		if p == "/api/v1/collections" && r.Method == http.MethodPost {
			params := app.readBodyParams(r)
			id, _ := app.store.insertReturningID(`INSERT INTO collections (account_id, title, description, created_at) VALUES (?, ?, ?, ?)`,
				acc.ID, params["title"], params["description"], time.Now().UTC().Format(time.RFC3339))
			writeJSON(w, http.StatusOK, map[string]any{"id": strconv.FormatInt(id, 10), "title": params["title"], "description": params["description"]})
			return true
		}
		rows, _ := app.store.db.Query(app.store.rebind(`SELECT id, title, COALESCE(description,'') FROM collections WHERE account_id = ? ORDER BY id DESC`), acc.ID)
		var out []map[string]any
		if rows != nil {
			defer rows.Close()
			for rows.Next() {
				var id int64
				var title, desc string
				if rows.Scan(&id, &title, &desc) == nil {
					out = append(out, map[string]any{"id": strconv.FormatInt(id, 10), "title": title, "description": desc})
				}
			}
		}
		if out == nil {
			out = []map[string]any{}
		}
		writeJSON(w, http.StatusOK, out)
		return true

	case p == "/api/v1/followed_tags":
		if acc == nil {
			writeJSON(w, http.StatusOK, []any{})
			return true
		}
		rows, _ := app.store.db.Query(app.store.rebind(`SELECT name FROM followed_hashtags WHERE account_id = ? ORDER BY name`), acc.ID)
		var out []map[string]any
		if rows != nil {
			defer rows.Close()
			for rows.Next() {
				var name string
				if rows.Scan(&name) == nil {
					out = append(out, map[string]any{"name": name, "url": fmt.Sprintf("https://%s/tag_%s", app.cfg.Domain, name), "following": true})
				}
			}
		}
		if out == nil {
			out = []map[string]any{}
		}
		writeJSON(w, http.StatusOK, out)
		return true

	case strings.HasPrefix(p, "/api/v1/tags/") && (strings.HasSuffix(p, "/follow") || strings.HasSuffix(p, "/unfollow")):
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return true
		}
		trimmed := strings.TrimPrefix(p, "/api/v1/tags/")
		parts := strings.Split(strings.Trim(trimmed, "/"), "/")
		tag := strings.ToLower(parts[0])
		isFollow := len(parts) > 1 && parts[1] == "follow"
		if isFollow {
			_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM followed_hashtags WHERE account_id = ? AND name = ?`), acc.ID, tag)
			_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO followed_hashtags (account_id, name, created_at) VALUES (?, ?, ?)`), acc.ID, tag, time.Now().UTC().Format(time.RFC3339))
		} else {
			_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM followed_hashtags WHERE account_id = ? AND name = ?`), acc.ID, tag)
		}
		writeJSON(w, http.StatusOK, map[string]any{"name": tag, "following": isFollow})
		return true

	case p == "/api/v1/notifications":
		if acc == nil {
			writeJSON(w, http.StatusOK, []any{})
			return true
		}
		type notifRow struct {
			id, fromID int64
			kind, cat  string
			stID       sql.NullInt64
		}
		rows, _ := app.store.db.Query(app.store.rebind(`SELECT id, from_account_id, type, status_id, created_at FROM notifications WHERE account_id = ? ORDER BY id DESC LIMIT 40`), acc.ID)
		var notifRows []notifRow
		fromSet := map[int64]bool{}
		stSet := map[int64]bool{}
		if rows != nil {
			for rows.Next() {
				var nr notifRow
				if rows.Scan(&nr.id, &nr.fromID, &nr.kind, &nr.stID, &nr.cat) == nil {
					notifRows = append(notifRows, nr)
					if nr.fromID > 0 {
						fromSet[nr.fromID] = true
					}
					if nr.stID.Valid && nr.stID.Int64 > 0 {
						stSet[nr.stID.Int64] = true
					}
				}
			}
			_ = rows.Close()
		}
		// Batch fetch all sender accounts in 1 query
		accMap := map[int64]*Account{}
		if len(fromSet) > 0 {
			phs := make([]string, 0, len(fromSet))
			args := make([]any, 0, len(fromSet))
			for fid := range fromSet {
				phs = append(phs, "?")
				args = append(args, fid)
			}
			arows, _ := app.store.db.Query(app.store.rebind(`SELECT `+accountCols+` FROM accounts WHERE id IN (`+strings.Join(phs, ",")+`)`), args...)
			if arows != nil {
				for arows.Next() {
					if a, err := scanAccount(arows); err == nil && a != nil {
						app.store.formatAccount(a)
						accMap[a.ID] = a
					}
				}
				_ = arows.Close()
			}
		}
		// Batch fetch all referenced statuses (+ author accounts) in 1 query
		stMap := map[int64]*Status{}
		if len(stSet) > 0 {
			phs := make([]string, 0, len(stSet))
			args := make([]any, 0, len(stSet))
			for sid := range stSet {
				phs = append(phs, "?")
				args = append(args, sid)
			}
			srows, _ := app.store.db.Query(app.store.rebind(`
				SELECT st.id, st.uri, st.content, COALESCE(st.media_attachments,'[]'), st.visibility, st.created_at,
				       a.id, a.username, COALESCE(a.domain,''), COALESCE(a.display_name,a.username), COALESCE(a.note,''), COALESCE(a.avatar,''), COALESCE(a.header,''), a.created_at
				FROM statuses st
				JOIN accounts a ON a.id = st.account_id
				WHERE st.id IN (`+strings.Join(phs, ",")+`)`), args...)
			if srows != nil {
				for srows.Next() {
					var st Status
					var sa Account
					var mediaRaw string
					if srows.Scan(&st.ID, &st.URI, &st.Content, &mediaRaw, &st.Visibility, &st.CreatedAt,
						&sa.ID, &sa.Username, &sa.Domain, &sa.DisplayName, &sa.Note, &sa.Avatar, &sa.Header, &sa.CreatedAt) == nil {
						app.store.formatAccount(&sa)
						st.Account = sa
						st.URL = fmt.Sprintf("https://%s/@%s/%d", app.store.domain, sa.Username, st.ID)
						st.MediaAttachments = []any{}
						if mediaRaw != "" && mediaRaw != "[]" {
							_ = json.Unmarshal([]byte(mediaRaw), &st.MediaAttachments)
						}
						st.Mentions = []any{}
						st.Tags = []any{}
						stMap[st.ID] = &st
					}
				}
				_ = srows.Close()
			}
		}
		out := make([]map[string]any, 0, len(notifRows))
		for _, nr := range notifRows {
			fromAcc, ok := accMap[nr.fromID]
			if !ok {
				continue
			}
			item := map[string]any{
				"id":         strconv.FormatInt(nr.id, 10),
				"type":       nr.kind,
				"created_at": nr.cat,
				"account":    fromAcc,
			}
			if nr.stID.Valid {
				if st, ok := stMap[nr.stID.Int64]; ok {
					item["status"] = st
				}
			}
			out = append(out, item)
		}
		writeJSON(w, http.StatusOK, out)
		return true

	case p == "/api/v1/notifications/unread_count":
		cnt := 0
		if acc != nil {
			_ = app.store.db.QueryRow(app.store.rebind(`SELECT COUNT(*) FROM notifications WHERE account_id = ? AND is_read = 0`), acc.ID).Scan(&cnt)
		}
		writeJSON(w, http.StatusOK, map[string]int{"count": cnt})
		return true

	case p == "/api/v1/notifications/clear" && r.Method == http.MethodPost:
		if acc != nil {
			_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM notifications WHERE account_id = ?`), acc.ID)
		}
		writeJSON(w, http.StatusOK, map[string]any{})
		return true

	case p == "/api/v1/follow_requests":
		if acc == nil {
			writeJSON(w, http.StatusOK, []any{})
			return true
		}
		rows, _ := app.store.db.Query(app.store.rebind(`
			SELECT a.id, a.username, COALESCE(a.domain,''), COALESCE(a.email,''), COALESCE(a.password_hash,''), COALESCE(a.display_name,a.username), COALESCE(a.note,''), COALESCE(a.avatar,''), COALESCE(a.header,''), COALESCE(a.public_key,''), COALESCE(a.private_key,''), COALESCE(a.inbox_url,''), a.created_at, COALESCE(a.role,'user'), COALESCE(a.otp_secret,''), COALESCE(a.fields,'[]'), COALESCE(a.also_known_as,'[]'), COALESCE(a.locked,0), COALESCE(a.discoverable,1), COALESCE(a.searchable,1), COALESCE(a.indexable,1), COALESCE(a.show_source,0), 0 AS bot, COALESCE(a.followers_count,0), COALESCE(a.following_count,0), COALESCE(a.statuses_count,0), COALESCE(a.email_notifications,0), COALESCE(a.smtp_host,''), COALESCE(a.smtp_port,587), COALESCE(a.smtp_user,''), COALESCE(a.smtp_pass,''), COALESCE(a.smtp_from,''), COALESCE(a.attribution_domains,'')
			FROM follows f
			JOIN accounts a ON a.id = f.account_id
			WHERE f.target_account_id = ? AND f.status = 'pending'`), acc.ID)
		out := make([]*Account, 0)
		if rows != nil {
			for rows.Next() {
				if a, err := scanAccount(rows); err == nil && a != nil {
					app.store.formatAccount(a)
					out = append(out, a)
				}
			}
			_ = rows.Close()
		}
		writeJSON(w, http.StatusOK, out)
		return true

	case p == "/api/v1/reports" && r.Method == http.MethodPost:
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return true
		}
		params := app.readBodyParams(r)
		targetID, _ := strconv.ParseInt(params["account_id"], 10, 64)
		id, _ := app.store.insertReturningID(`INSERT INTO reports (account_id, target_account_id, category, comment, status, created_at) VALUES (?, ?, ?, ?, 'pending', ?)`,
			acc.ID, targetID, params["category"], params["comment"], time.Now().UTC().Format(time.RFC3339))
		writeJSON(w, http.StatusOK, map[string]any{"id": strconv.FormatInt(id, 10), "action_taken": false})
		return true

	case strings.HasPrefix(p, "/api/v1/export/"):
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return true
		}
		kind := strings.TrimPrefix(p, "/api/v1/export/")
		if kind == "posts" {
			items, _ := app.store.GetTimeline(false, acc.ID, 500)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Disposition", `attachment; filename="posts.json"`)
			_ = json.NewEncoder(w).Encode(items)
			return true
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.csv"`, kind))
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"Account address", "Show boosts", "Notify on new posts", "Languages"})
		cw.Flush()
		return true

	case p == "/api/v1/timelines/tag/" || strings.HasPrefix(p, "/api/v1/timelines/tag/"):
		tag := strings.ToLower(strings.TrimPrefix(p, "/api/v1/timelines/tag/"))
		rows, _ := app.store.db.Query(app.store.rebind(`SELECT status_id FROM status_hashtags WHERE hashtag = ? ORDER BY status_id DESC LIMIT 40`), tag)
		var out []Status
		var viewerID int64
		if acc != nil {
			viewerID = acc.ID
		}
		if rows != nil {
			defer rows.Close()
			for rows.Next() {
				var sid int64
				if rows.Scan(&sid) == nil {
					if st, err := app.store.GetStatusByID(sid, viewerID); err == nil {
						out = append(out, *st)
					}
				}
			}
		}
		if out == nil {
			out = []Status{}
		}
		writeJSON(w, http.StatusOK, out)
		return true
	}
	return false
}
