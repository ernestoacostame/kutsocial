package main

import (
	"archive/zip"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	ksAdminCookie = "kutsocial_admin"
	appVersion    = "2.1.115"
)

func generateTOTPSecret() string {
	buf := make([]byte, 20)
	_, _ = rand.Read(buf)
	return strings.TrimRight(base32.StdEncoding.EncodeToString(buf), "=")
}

func verifyTOTP(secret, code string) bool {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	secret = strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""), "=")
	if len(code) != 6 || secret == "" {
		return false
	}
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(secret))
	if err != nil {
		return false
	}
	now := time.Now().Unix() / 30
	for off := int64(-1); off <= 1; off++ {
		var msg [8]byte
		binary.BigEndian.PutUint64(msg[:], uint64(now+off))
		mac := hmac.New(sha1.New, key)
		mac.Write(msg[:])
		sum := mac.Sum(nil)
		idx := sum[len(sum)-1] & 0x0f
		bin := (int(sum[idx])&0x7f)<<24 | (int(sum[idx+1])&0xff)<<16 | (int(sum[idx+2])&0xff)<<8 | (int(sum[idx+3]) & 0xff)
		if fmt.Sprintf("%06d", bin%1000000) == code {
			return true
		}
	}
	return false
}

func (app *App) signAdmin(username string) string {
	mac := hmac.New(sha256.New, []byte(app.cfg.SessionSecret))
	mac.Write([]byte(username))
	return username + "." + hex.EncodeToString(mac.Sum(nil))
}

func (app *App) currentAdminUser(r *http.Request) string {
	c, err := r.Cookie(ksAdminCookie)
	if err != nil || c.Value == "" {
		return ""
	}
	parts := strings.SplitN(c.Value, ".", 2)
	if len(parts) != 2 {
		return ""
	}
	if hmac.Equal([]byte(app.signAdmin(parts[0])), []byte(c.Value)) {
		return parts[0]
	}
	return ""
}

func (app *App) generateCSRF(user string) string {
	bucket := time.Now().Unix() / 3600
	mac := hmac.New(sha256.New, []byte(app.cfg.SessionSecret))
	mac.Write([]byte(fmt.Sprintf("csrf:%s|%d", user, bucket)))
	return hex.EncodeToString(mac.Sum(nil))
}

func (app *App) verifyCSRF(user, tok string) bool {
	if tok == "" {
		return false
	}
	nowB := time.Now().Unix() / 3600
	for b := nowB - 12; b <= nowB+1; b++ {
		mac := hmac.New(sha256.New, []byte(app.cfg.SessionSecret))
		mac.Write([]byte(fmt.Sprintf("csrf:%s|%d", user, b)))
		if hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(tok)) {
			return true
		}
	}
	return false
}

func (app *App) handleAdmin(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	lang := app.detectLang(r)
	siteTitle := app.store.GetOption("site_title", app.cfg.SiteTitle)

	if p == "/admin/login" {
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			u := strings.TrimPrefix(strings.TrimSpace(r.FormValue("username")), "@")
			acc, err := app.store.GetAccountByUsername(u, "")
			if err != nil || (acc.Role != "" && acc.Role != "admin" && acc.Role != "owner") {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_ = app.tmpl.ExecuteTemplate(w, "admin_login.html", map[string]any{
					"SiteTitle": siteTitle, "Lang": lang, "CSRF": app.generateCSRF("anon"), "Error": "Credenciales o permisos incorrectos",
				})
				return
			}
			if r.FormValue("step_2fa") == "1" {
				if !verifyTOTP(acc.OTPSecret, r.FormValue("otp_code")) {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					_ = app.tmpl.ExecuteTemplate(w, "admin_login.html", map[string]any{
						"SiteTitle": siteTitle, "Lang": lang, "CSRF": app.generateCSRF("anon"), "Step2FA": true, "PendingUser": acc.Username, "Error": "Código 2FA inválido",
					})
					return
				}
			} else {
				if !verifyBcrypt(r.FormValue("password"), acc.PasswordHash) {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					_ = app.tmpl.ExecuteTemplate(w, "admin_login.html", map[string]any{
						"SiteTitle": siteTitle, "Lang": lang, "CSRF": app.generateCSRF("anon"), "Error": "Credenciales incorrectas",
					})
					return
				}
				if acc.OTPSecret != "" {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					_ = app.tmpl.ExecuteTemplate(w, "admin_login.html", map[string]any{
						"SiteTitle": siteTitle, "Lang": lang, "CSRF": app.generateCSRF("anon"), "Step2FA": true, "PendingUser": acc.Username,
					})
					return
				}
			}
			days, _ := strconv.Atoi(app.store.GetOption("admin_session_days", "30"))
			if days <= 0 {
				days = 30
			}
			http.SetCookie(w, &http.Cookie{
				Name: ksAdminCookie, Value: app.signAdmin(acc.Username), Path: "/",
				MaxAge: days * 86400, HttpOnly: true, SameSite: http.SameSiteLaxMode,
			})
			redir := r.URL.Query().Get("redirect")
			if redir == "" || !strings.HasPrefix(redir, "/") {
				redir = "/admin/dashboard/general"
			}
			http.Redirect(w, r, redir, http.StatusSeeOther)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = app.tmpl.ExecuteTemplate(w, "admin_login.html", map[string]any{
			"SiteTitle": siteTitle, "Lang": lang, "CSRF": app.generateCSRF("anon"),
		})
		return
	}

	if p == "/admin/logout" {
		http.SetCookie(w, &http.Cookie{Name: ksAdminCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}

	user := app.currentAdminUser(r)
	if user == "" {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	curAcc, err := app.store.GetAccountByUsername(user, "")
	if err != nil {
		curAcc = &Account{Username: user, Role: "admin"}
	}

	// Handle POST actions
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		if csrf := r.FormValue("csrf_token"); csrf != "" && !app.verifyCSRF(user, csrf) {
			http.Redirect(w, r, "/admin/dashboard/general?err=csrf", http.StatusSeeOther)
			return
		}
		switch p {
		case "/admin/settings":
			_ = app.store.UpsertOption("site_title", r.FormValue("site_title"))
			_ = app.store.UpsertOption("site_description", r.FormValue("site_description"))
			_ = app.store.UpsertOption("site_language", r.FormValue("site_language"))
			_ = app.store.UpsertOption("ui_theme", r.FormValue("ui_theme"))
			_ = app.store.UpsertOption("max_toot_chars", r.FormValue("max_toot_chars"))
			_ = app.store.UpsertOption("giphy_api_key", r.FormValue("giphy_api_key"))
			_ = app.store.UpsertOption("update_github_token", r.FormValue("update_github_token"))
			_ = app.store.UpsertOption("auto_boost_accounts", strings.TrimSpace(r.FormValue("auto_boost_accounts")))
			_ = app.store.UpsertOption("auto_boost_target", strings.TrimSpace(r.FormValue("auto_boost_target")))
			if navItems := r.Form["sidebar_nav_items[]"]; len(navItems) > 0 {
				if nb, err := json.Marshal(navItems); err == nil {
					_ = app.store.UpsertOption("sidebar_nav_items", string(nb))
				}
			}
			emNotif := 0
			if r.FormValue("email_notifications") == "1" {
				emNotif = 1
			}
			smtpPort, _ := strconv.Atoi(r.FormValue("smtp_port"))
			if smtpPort <= 0 {
				smtpPort = 587
			}
			_, _ = app.store.db.Exec(app.store.rebind(`UPDATE accounts SET email_notifications=?, smtp_host=?, smtp_port=?, smtp_user=?, smtp_pass=?, smtp_from=?, attribution_domains=? WHERE id=?`),
				emNotif, r.FormValue("smtp_host"), smtpPort, r.FormValue("smtp_user"), r.FormValue("smtp_pass"), r.FormValue("smtp_from"), r.FormValue("attribution_domains"), curAcc.ID)
			http.Redirect(w, r, "/admin/dashboard/general?saved=1", http.StatusSeeOther)
			return

		case "/admin/security/password":
			cur := r.FormValue("current_password")
			nw := r.FormValue("new_password")
			cf := r.FormValue("confirm_password")
			if len(nw) < 8 || nw != cf || !verifyBcrypt(cur, curAcc.PasswordHash) {
				http.Redirect(w, r, "/admin/dashboard/security?err=password", http.StatusSeeOther)
				return
			}
			if h, err := bcrypt.GenerateFromPassword([]byte(nw), bcrypt.DefaultCost); err == nil {
				_, _ = app.store.db.Exec(app.store.rebind(`UPDATE accounts SET password_hash = ? WHERE id = ?`), string(h), curAcc.ID)
			}
			http.Redirect(w, r, "/admin/dashboard/security?saved=1", http.StatusSeeOther)
			return

		case "/admin/security/2fa/setup":
			sec := generateTOTPSecret()
			_ = app.store.UpsertOption("admin_2fa_pending_secret", sec)
			http.Redirect(w, r, "/admin/dashboard/security?setup_2fa=1", http.StatusSeeOther)
			return

		case "/admin/security/2fa/verify":
			sec := r.FormValue("secret")
			if verifyTOTP(sec, r.FormValue("otp_code")) {
				_, _ = app.store.db.Exec(app.store.rebind(`UPDATE accounts SET otp_secret = ? WHERE id = ?`), sec, curAcc.ID)
				http.Redirect(w, r, "/admin/dashboard/security?saved=1", http.StatusSeeOther)
				return
			}
			http.Redirect(w, r, "/admin/dashboard/security?err=2fa", http.StatusSeeOther)
			return

		case "/admin/security/2fa/disable":
			if verifyBcrypt(r.FormValue("confirm_password"), curAcc.PasswordHash) {
				_, _ = app.store.db.Exec(app.store.rebind(`UPDATE accounts SET otp_secret = '' WHERE id = ?`), curAcc.ID)
				http.Redirect(w, r, "/admin/dashboard/security?saved=1", http.StatusSeeOther)
				return
			}
			http.Redirect(w, r, "/admin/dashboard/security?err=password", http.StatusSeeOther)
			return

		case "/admin/security/session_duration":
			_ = app.store.UpsertOption("admin_session_days", r.FormValue("admin_session_days"))
			http.Redirect(w, r, "/admin/dashboard/security?saved=1", http.StatusSeeOther)
			return

		case "/admin/users/create":
			uname := strings.ToLower(strings.TrimSpace(r.FormValue("username")))
			pw := r.FormValue("password")
			role := r.FormValue("role")
			if role != "admin" {
				role = "user"
			}
			if uname != "" && len(pw) >= 8 {
				if h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost); err == nil {
					pub, priv, _ := generateRSAKeyPair()
					_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO accounts (username, email, password_hash, display_name, role, public_key, private_key, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`),
						uname, r.FormValue("email"), string(h), uname, role, pub, priv, time.Now().UTC().Format(time.RFC3339))
				}
			}
			http.Redirect(w, r, "/admin/dashboard/users?saved=1", http.StatusSeeOther)
			return

		case "/admin/users/role":
			aid, _ := strconv.ParseInt(r.FormValue("account_id"), 10, 64)
			role := r.FormValue("role")
			if aid > 0 && aid != curAcc.ID && (role == "user" || role == "admin" || role == "owner") {
				_, _ = app.store.db.Exec(app.store.rebind(`UPDATE accounts SET role = ? WHERE id = ?`), role, aid)
			}
			http.Redirect(w, r, "/admin/dashboard/users?saved=1", http.StatusSeeOther)
			return

		case "/admin/users/delete":
			aid, _ := strconv.ParseInt(r.FormValue("account_id"), 10, 64)
			if aid > 0 && aid != curAcc.ID {
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM accounts WHERE id = ?`), aid)
			}
			http.Redirect(w, r, "/admin/dashboard/users?saved=1", http.StatusSeeOther)
			return

		case "/admin/moderation/block":
			tp := r.FormValue("type")
			if tp == "" {
				tp = "domain"
			}
			tgt := strings.TrimSpace(r.FormValue("target"))
			if tgt == "" {
				tgt = strings.TrimSpace(r.FormValue("domain"))
			}
			if tgt != "" {
				_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO moderation_blocks (type, target, created_at) VALUES (?, ?, ?)`),
					tp, tgt, time.Now().UTC().Format(time.RFC3339))
			}
			http.Redirect(w, r, "/admin/dashboard/moderation?saved=1", http.StatusSeeOther)
			return

		case "/admin/moderation/unblock":
			id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
			if id > 0 {
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM moderation_blocks WHERE id = ?`), id)
			}
			http.Redirect(w, r, "/admin/dashboard/moderation?saved=1", http.StatusSeeOther)
			return

		case "/admin/moderation/report/resolve":
			id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
			_, _ = app.store.db.Exec(app.store.rebind(`UPDATE reports SET status = 'resolved' WHERE id = ?`), id)
			http.Redirect(w, r, "/admin/dashboard/moderation?saved=1", http.StatusSeeOther)
			return

		case "/admin/moderation/report/delete":
			id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
			_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM reports WHERE id = ?`), id)
			http.Redirect(w, r, "/admin/dashboard/moderation?saved=1", http.StatusSeeOther)
			return

		case "/admin/relays":
			inb := strings.TrimSpace(r.FormValue("inbox_url"))
			if strings.HasPrefix(inb, "http://") || strings.HasPrefix(inb, "https://") {
				_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO relays (inbox_url, status, created_at) VALUES (?, 'pending', ?)`),
					inb, time.Now().UTC().Format(time.RFC3339))
				actorURL := fmt.Sprintf("https://%s/users/%s", app.cfg.Domain, curAcc.Username)
				app.store.EnqueueJob("Follow", inb, map[string]any{
					"@context": "https://www.w3.org/ns/activitystreams",
					"id":       actorURL + "/follow-relay/" + randHex(6),
					"type":     "Follow",
					"actor":    actorURL,
					"object":   "https://www.w3.org/ns/activitystreams#Public",
				})
			}
			http.Redirect(w, r, "/admin/dashboard/relays?saved=1", http.StatusSeeOther)
			return

		case "/admin/relays/delete":
			id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
			var inb string
			_ = app.store.db.QueryRow(app.store.rebind(`SELECT inbox_url FROM relays WHERE id = ?`), id).Scan(&inb)
			if inb != "" {
				actorURL := fmt.Sprintf("https://%s/users/%s", app.cfg.Domain, curAcc.Username)
				app.store.EnqueueJob("Undo", inb, map[string]any{
					"@context": "https://www.w3.org/ns/activitystreams",
					"id":       actorURL + "/undo-relay/" + randHex(6),
					"type":     "Undo",
					"actor":    actorURL,
					"object":   map[string]any{"type": "Follow", "actor": actorURL, "object": "https://www.w3.org/ns/activitystreams#Public"},
				})
			}
			_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM relays WHERE id = ?`), id)
			http.Redirect(w, r, "/admin/dashboard/relays?saved=1", http.StatusSeeOther)
			return

		case "/admin/maintenance/clean":
			if r.FormValue("clear_jobs") == "1" {
				_, _ = app.store.db.Exec(`DELETE FROM jobs WHERE status IN ('completed','failed')`)
			}
			if r.FormValue("clear_cache") == "1" {
				_ = os.RemoveAll(filepath.Join(app.cfg.DataDir, "data", "cache"))
				_ = os.MkdirAll(filepath.Join(app.cfg.DataDir, "data", "cache"), 0o755)
			}
			if r.FormValue("vacuum_db") == "1" && app.cfg.DBDriver == "sqlite" {
				_, _ = app.store.db.Exec(`VACUUM`)
			}
			http.Redirect(w, r, "/admin/dashboard/maintenance?saved=1", http.StatusSeeOther)
			return

		case "/admin/backups/create-db":
			bdir := filepath.Join(app.cfg.DataDir, "data", "backups")
			_ = os.MkdirAll(bdir, 0o755)
			ts := time.Now().Format("20060102-150405")
			switch app.cfg.DBDriver {
			case "pgsql":
				dst := filepath.Join(bdir, fmt.Sprintf("db-backup-%s.sql", ts))
				cmd := exec.Command("pg_dump", "-h", app.cfg.DBHost, "-p", app.cfg.DBPort, "-U", app.cfg.DBUser, "-f", dst, app.cfg.DBName)
				cmd.Env = append(os.Environ(), "PGPASSWORD="+app.cfg.DBPass)
				if err := cmd.Run(); err != nil {
					http.Redirect(w, r, "/admin/dashboard/backups?err="+err.Error(), http.StatusSeeOther)
					return
				}
			case "mysql":
				dst := filepath.Join(bdir, fmt.Sprintf("db-backup-%s.sql", ts))
				bin := "mariadb-dump"
				if _, err := exec.LookPath(bin); err != nil {
					bin = "mysqldump"
				}
				args := []string{"-h", app.cfg.DBHost, "-P", app.cfg.DBPort, "-u", app.cfg.DBUser}
				if app.cfg.DBPass != "" {
					args = append(args, "-p"+app.cfg.DBPass)
				}
				args = append(args, app.cfg.DBName, "-r", dst)
				if err := exec.Command(bin, args...).Run(); err != nil {
					http.Redirect(w, r, "/admin/dashboard/backups?err="+err.Error(), http.StatusSeeOther)
					return
				}
			default:
				dst := filepath.Join(bdir, fmt.Sprintf("db-backup-%s.sqlite", ts))
				_, _ = app.store.db.Exec(`VACUUM INTO '` + strings.ReplaceAll(dst, "'", "''") + `'`)
			}
			http.Redirect(w, r, "/admin/dashboard/backups?saved=1", http.StatusSeeOther)
			return

		case "/admin/backups/create-full":
			bdir := filepath.Join(app.cfg.DataDir, "data", "backups")
			_ = os.MkdirAll(bdir, 0o755)
			dst := filepath.Join(bdir, fmt.Sprintf("full-backup-%s.zip", time.Now().Format("20060102-150405")))
			if f, err := os.Create(dst); err == nil {
				zw := zip.NewWriter(f)
				_ = filepath.Walk(app.cfg.DataDir, func(path string, info os.FileInfo, err error) error {
					if err != nil || info.IsDir() || strings.Contains(path, "data/backups") || strings.Contains(path, ".git") {
						return nil
					}
					rel, _ := filepath.Rel(app.cfg.DataDir, path)
					if zf, err := zw.Create(filepath.ToSlash(rel)); err == nil {
						if sf, err := os.Open(path); err == nil {
							_, _ = io.Copy(zf, sf)
							_ = sf.Close()
						}
					}
					return nil
				})
				_ = zw.Close()
				_ = f.Close()
			}
			http.Redirect(w, r, "/admin/dashboard/backups?saved=1", http.StatusSeeOther)
			return

		case "/admin/backups/delete":
			fn := filepath.Base(r.FormValue("file"))
			if fn != "" && fn != "." {
				_ = os.Remove(filepath.Join(app.cfg.DataDir, "data", "backups", fn))
			}
			http.Redirect(w, r, "/admin/dashboard/backups?saved=1", http.StatusSeeOther)
			return

		case "/admin/update/action":
			act := r.FormValue("action")
			if act == "check" {
				app.checkGitHubSocialUpdate()
			} else if act == "apply" {
				_ = app.applySocialBinaryUpdate()
			}
			http.Redirect(w, r, "/admin/dashboard/update?saved=1", http.StatusSeeOther)
			return
		}
	}

	if p == "/admin/backups/download" {
		fn := filepath.Base(r.URL.Query().Get("file"))
		fp := filepath.Join(app.cfg.DataDir, "data", "backups", fn)
		if _, err := os.Stat(fp); err == nil {
			w.Header().Set("Content-Disposition", `attachment; filename="`+fn+`"`)
			http.ServeFile(w, r, fp)
			return
		}
		http.NotFound(w, r)
		return
	}

	tab := "general"
	if strings.HasPrefix(p, "/admin/dashboard/") {
		tab = strings.TrimPrefix(p, "/admin/dashboard/")
	}
	if tab == "" {
		tab = "general"
	}

	usersCount, postsCount := app.store.Counts()

	type blockRow struct {
		ID     int64
		Type   string
		Target string
	}
	var blocks []blockRow
	if rows, err := app.store.db.Query(`SELECT id, COALESCE(type,'domain'), COALESCE(target,'') FROM moderation_blocks ORDER BY id DESC`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var b blockRow
			if rows.Scan(&b.ID, &b.Type, &b.Target) == nil {
				blocks = append(blocks, b)
			}
		}
	}

	type reportRow struct {
		ID       int64
		Category string
		Comment  string
		Status   string
	}
	var reports []reportRow
	if rows, err := app.store.db.Query(`SELECT id, COALESCE(category,'other'), COALESCE(comment,''), COALESCE(status,'pending') FROM reports ORDER BY id DESC LIMIT 50`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var rp reportRow
			if rows.Scan(&rp.ID, &rp.Category, &rp.Comment, &rp.Status) == nil {
				reports = append(reports, rp)
			}
		}
	}

	type relayRow struct {
		ID       int64
		InboxURL string
		Status   string
	}
	var relays []relayRow
	if rows, err := app.store.db.Query(`SELECT id, inbox_url, COALESCE(status,'pending') FROM relays ORDER BY id DESC`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var rl relayRow
			if rows.Scan(&rl.ID, &rl.InboxURL, &rl.Status) == nil {
				relays = append(relays, rl)
			}
		}
	}

	var localUsers []Account
	if rows, err := app.store.db.Query(`SELECT id FROM accounts WHERE (domain IS NULL OR domain = '') ORDER BY id ASC`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var aid int64
			if rows.Scan(&aid) == nil {
				if a, err := app.store.GetAccountByID(aid); err == nil {
					localUsers = append(localUsers, *a)
				}
			}
		}
	}

	type backupRow struct {
		Name   string
		SizeKB string
	}
	var backups []backupRow
	if entries, err := os.ReadDir(filepath.Join(app.cfg.DataDir, "data", "backups")); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				info, _ := e.Info()
				sz := int64(0)
				if info != nil {
					sz = info.Size()
				}
				backups = append(backups, backupRow{Name: e.Name(), SizeKB: fmt.Sprintf("%.1f KB", float64(sz)/1024.0)})
			}
		}
		sort.Slice(backups, func(i, j int) bool { return backups[i].Name > backups[j].Name })
	}

	var updCache map[string]any
	if b, err := os.ReadFile(filepath.Join(app.cfg.DataDir, "data", "cache", "update_check.json")); err == nil {
		_ = json.Unmarshal(b, &updCache)
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = app.tmpl.ExecuteTemplate(w, "admin_dashboard.html", map[string]any{
		"Lang":          lang,
		"Tab":           tab,
		"User":          user,
		"UserObj":       curAcc,
		"CSRF":          app.generateCSRF(user),
		"Version":       appVersion,
		"DBEngine":      strings.ToUpper(app.cfg.DBDriver),
		"Domain":        app.cfg.Domain,
		"SiteTitle":     siteTitle,
		"SiteDesc":      app.store.GetOption("site_description", "Instancia KutSocial"),
		"SiteLang":      app.store.GetOption("site_language", "es"),
		"UITheme":       app.store.GetOption("ui_theme", "classic"),
		"MaxChars":      app.store.GetOption("max_toot_chars", "500"),
		"GiphyKey":      app.store.GetOption("giphy_api_key", ""),
		"GithubToken":       app.store.GetOption("update_github_token", ""),
		"AutoBoostAccounts": app.store.GetOption("auto_boost_accounts", ""),
		"AutoBoostTarget":   app.store.GetOption("auto_boost_target", ""),
		"SessionDays":   app.store.GetOption("admin_session_days", "30"),
		"PendingSecret": generateTOTPSecret(),
		"UsersCount":    usersCount,
		"PostsCount":    postsCount,
		"LocalUsers":    localUsers,
		"Blocks":        blocks,
		"Reports":       reports,
		"Relays":        relays,
		"Backups":       backups,
		"UpdateCache":   updCache,
		"Saved":         r.URL.Query().Get("saved") == "1",
		"MsgError":      r.URL.Query().Get("err"),
	})
}

func (app *App) checkGitHubSocialUpdate() {
	req, err := http.NewRequest(http.MethodGet, "https://api.github.com/repos/ernestoacostame/kutsocial/releases/latest", nil)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", "KutSocial-Go/"+appVersion)
	if tok := app.store.GetOption("update_github_token", ""); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := (&http.Client{Timeout: 12 * time.Second}).Do(req)
	if err != nil || resp.StatusCode >= 400 {
		return
	}
	defer resp.Body.Close()
	var gh struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if json.NewDecoder(resp.Body).Decode(&gh) != nil {
		return
	}
	var dlURL string
	target := runtime.GOOS + "-" + runtime.GOARCH
	for _, a := range gh.Assets {
		if strings.Contains(strings.ToLower(a.Name), target) {
			dlURL = a.BrowserDownloadURL
			break
		}
	}
	cache := map[string]any{
		"TagName":     gh.TagName,
		"CheckedAt":   time.Now().Format("02/01/2006 15:04"),
		"DownloadURL": dlURL,
		"Available":   strings.TrimPrefix(gh.TagName, "v") != appVersion,
	}
	cdir := filepath.Join(app.cfg.DataDir, "data", "cache")
	_ = os.MkdirAll(cdir, 0o755)
	if b, err := json.MarshalIndent(cache, "", "    "); err == nil {
		_ = os.WriteFile(filepath.Join(cdir, "update_check.json"), b, 0o644)
	}
}

func (app *App) applySocialBinaryUpdate() error {
	var cache struct {
		TagName     string `json:"TagName"`
		DownloadURL string `json:"DownloadURL"`
	}
	b, err := os.ReadFile(filepath.Join(app.cfg.DataDir, "data", "cache", "update_check.json"))
	if err != nil || json.Unmarshal(b, &cache) != nil || cache.DownloadURL == "" {
		return fmt.Errorf("no download url")
	}
	execPath, err := os.Executable()
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Timeout: 120 * time.Second}).Get(cache.DownloadURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	tmp := execPath + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, _ = io.Copy(out, io.LimitReader(resp.Body, 128<<20))
	_ = out.Close()
	if cur, err := os.ReadFile(execPath); err == nil {
		_ = os.WriteFile(execPath+".bak-v"+appVersion, cur, 0o755)
	}
	if err := os.Rename(tmp, execPath); err != nil {
		return err
	}
	go func() {
		time.Sleep(500 * time.Millisecond)
		os.Exit(0)
	}()
	return nil
}
