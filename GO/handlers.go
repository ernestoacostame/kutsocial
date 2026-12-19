package main

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"html/template"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

//go:embed web/templates/*.html static/* static/fonts/* static/js/*
var tmplFS embed.FS

type cachedAsset struct {
	raw     []byte
	gz      []byte
	ctype   string
}

var (
	assetCacheMu sync.RWMutex
	assetCache   = map[string]cachedAsset{}
)

func serveEmbeddedAssetGzip(w http.ResponseWriter, r *http.Request, embedPath string) bool {
	assetCacheMu.RLock()
	ent, ok := assetCache[embedPath]
	assetCacheMu.RUnlock()
	if !ok {
		raw, err := tmplFS.ReadFile(embedPath)
		if err != nil {
			return false
		}
		ct := mime.TypeByExtension(filepath.Ext(embedPath))
		if ct == "" {
			ct = "application/octet-stream"
		}
		if strings.HasPrefix(embedPath, "static/") && strings.HasSuffix(embedPath, ".js") {
			ct = "application/javascript; charset=utf-8"
		} else if strings.HasSuffix(embedPath, ".css") {
			ct = "text/css; charset=utf-8"
		} else if strings.HasSuffix(embedPath, ".svg") {
			ct = "image/svg+xml"
		}
		var gzBuf bytes.Buffer
		gw, _ := gzip.NewWriterLevel(&gzBuf, gzip.BestSpeed)
		_, _ = gw.Write(raw)
		_ = gw.Close()
		ent = cachedAsset{raw: raw, gz: gzBuf.Bytes(), ctype: ct}
		assetCacheMu.Lock()
		assetCache[embedPath] = ent
		assetCacheMu.Unlock()
	}
	w.Header().Set("Content-Type", ent.ctype)
	w.Header().Set("Vary", "Accept-Encoding")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && len(ent.gz) < len(ent.raw) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", strconv.Itoa(len(ent.gz)))
		_, _ = w.Write(ent.gz)
		return true
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(ent.raw)))
	_, _ = w.Write(ent.raw)
	return true
}

type App struct {
	cfg   *Config
	store *Store
	hub   *SSEHub
	tmpl  *template.Template
}

func NewApp(cfg *Config, store *Store) *App {
	funcs := template.FuncMap{
		"tr": func(lang, key string) string {
			return trSocial(lang, key, key)
		},
		"safeHTML": func(s string) template.HTML { return template.HTML(s) },
	}
	tmpl := template.Must(template.New("").Funcs(funcs).ParseFS(tmplFS, "web/templates/*.html"))
	return &App{
		cfg:   cfg,
		store: store,
		hub:   NewSSEHub(),
		tmpl:  tmpl,
	}
}

func (app *App) detectLang(r *http.Request) string {
	if c, err := r.Cookie("kutsocial_lang"); err == nil && (c.Value == "es" || c.Value == "en") {
		return c.Value
	}
	if l := app.store.GetOption("site_language", "es"); l == "en" {
		return "en"
	}
	return "es"
}

func (app *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-CSRF-Token")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Expose-Headers", "Link, X-RateLimit-Limit, X-RateLimit-Remaining, X-RateLimit-Reset")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	p := r.URL.Path

	if strings.HasPrefix(p, "/lang/") {
		code := strings.TrimPrefix(p, "/lang/")
		if code != "en" {
			code = "es"
		}
		http.SetCookie(w, &http.Cookie{Name: "kutsocial_lang", Value: code, Path: "/", MaxAge: 31536000, SameSite: http.SameSiteLaxMode})
		ref := r.Header.Get("Referer")
		if ref == "" {
			ref = "/"
		}
		http.Redirect(w, r, ref, http.StatusFound)
		return
	}

	// Fast-asset map matching KutSocial PHP index.php (DataDir first, embedded static/ fallback)
	fastAssets := map[string][2]string{
		"/assets/pages.css":          {"src/views/pages/pages.css", "static/pages.css"},
		"/assets/pages.js":           {"src/views/pages/pages.js", "static/pages.js"},
		"/assets/m5-features.css":    {"src/views/pages/m5-features.css", "static/m5-features.css"},
		"/assets/admin.css":          {"assets/admin.css", "static/admin.css"},
		"/assets/theme-mastodon.css": {"assets/theme-mastodon.css", "static/theme-mastodon.css"},
		"/assets/fonts.css":          {"assets/fonts.css", "static/fonts.css"},
		"/assets/js/purify.min.js":   {"assets/js/purify.min.js", "static/js/purify.min.js"},
		"/assets/default-avatar.svg": {"assets/default-avatar.svg", "static/default-avatar.svg"},
		"/assets/default-header.svg": {"assets/default-header.svg", "static/default-header.svg"},
		"/favicon.svg":               {"favicon.svg", "static/favicon.svg"},
		"/kutsocial_logo.svg":        {"kutsocial_logo.svg", "static/kutsocial_logo.svg"},
	}
	if pair, ok := fastAssets[p]; ok {
		if serveEmbeddedAssetGzip(w, r, pair[1]) {
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=86400")
		fp := filepath.Join(app.cfg.DataDir, pair[0])
		if _, err := os.Stat(fp); err == nil {
			http.ServeFile(w, r, fp)
			return
		}
		http.NotFound(w, r)
		return
	}

	if strings.HasPrefix(p, "/assets/fonts/") {
		fp := filepath.Join(app.cfg.DataDir, strings.TrimPrefix(p, "/"))
		if _, err := os.Stat(fp); err == nil {
			http.ServeFile(w, r, fp)
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/static/fonts/" + strings.TrimPrefix(p, "/assets/fonts/")
		http.FileServer(http.FS(tmplFS)).ServeHTTP(w, r2)
		return
	}

	if strings.HasPrefix(p, "/data/uploads/") || strings.HasPrefix(p, "/assets/") {
		baseDir := filepath.Clean(app.cfg.DataDir)
		rel := strings.TrimPrefix(p, "/")
		cleanRel := filepath.Clean(rel)
		if strings.HasPrefix(cleanRel, "..") || strings.Contains(rel, "\x00") {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		candidates := []string{filepath.Join(baseDir, cleanRel)}
		if strings.HasPrefix(p, "/data/uploads/") {
			subRel := filepath.Clean(strings.TrimPrefix(p, "/data/"))
			if !strings.HasPrefix(subRel, "..") {
				candidates = append(candidates, filepath.Join(baseDir, subRel))
			}
		}
		for _, fp := range candidates {
			if strings.HasPrefix(fp, baseDir+string(filepath.Separator)) {
				if fi, err := os.Stat(fp); err == nil && !fi.IsDir() {
					http.ServeFile(w, r, fp)
					return
				}
			}
		}
		http.NotFound(w, r)
		return
	}

	switch {
	case p == "/.well-known/webfinger":
		app.handleWebfinger(w, r)
	case p == "/.well-known/host-meta":
		app.handleHostMeta(w, r)
	case p == "/.well-known/nodeinfo":
		app.handleNodeInfoWellKnown(w, r)
	case p == "/nodeinfo/2.0" || p == "/nodeinfo/2.0.json":
		app.handleNodeInfo20(w, r)
	case p == "/nodeinfo/2.1" || p == "/nodeinfo/2.1.json":
		app.handleNodeInfo21(w, r)
	case strings.HasPrefix(p, "/users/"):
		segs := strings.Split(strings.Trim(p, "/"), "/")
		if len(segs) == 2 {
			app.handleActor(w, r, segs[1])
			return
		}
		if len(segs) == 3 && segs[2] == "inbox" && r.Method == http.MethodPost {
			app.handleInbox(w, r, segs[1])
			return
		}
		if len(segs) == 3 && (segs[2] == "outbox" || segs[2] == "followers" || segs[2] == "following") {
			app.handleAPCollection(w, r, segs[1], segs[2])
			return
		}
		if len(segs) == 4 && segs[2] == "statuses" {
			app.handleStatusNote(w, r, segs[1], segs[3])
			return
		}
		writeAPJSON(w, http.StatusOK, map[string]any{"@context": "https://www.w3.org/ns/activitystreams", "type": "OrderedCollection", "totalItems": 0, "orderedItems": []any{}})
	case p == "/inbox" && r.Method == http.MethodPost:
		app.handleInbox(w, r, "")
	case p == "/admin" || strings.HasPrefix(p, "/admin/"):
		app.handleAdmin(w, r)
	case strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/oauth/"):
		app.handleAPI(w, r)
	default:
		app.handleFrontendRoute(w, r)
	}
}

func (app *App) handleFrontendRoute(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/p" {
		http.Redirect(w, r, "/public", http.StatusFound)
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/p")
	if p == "" {
		p = "/"
	}

	section := "feed"
	timeline := "public"
	var profileID any = nil
	var threadID any = nil

	switch {
	case p == "/" || p == "/public":
		section, timeline = "feed", "public"
	case p == "/home":
		section, timeline = "feed", "home"
	case p == "/local":
		section, timeline = "feed", "local"
	case p == "/bookmarks":
		section, timeline = "feed", "bookmarks"
	case p == "/favourites" || p == "/liked":
		section, timeline = "feed", "favourites"
	case p == "/direct" || p == "/messages":
		section, timeline = "feed", "direct"
	case p == "/explore":
		section = "explore"
	case p == "/catchup":
		section = "catchup"
	case p == "/notifications":
		section = "notifications"
	case p == "/lists" || strings.HasPrefix(p, "/list_"):
		section = "lists"
	case p == "/collections":
		section = "collections"
	case p == "/followed-hashtags":
		section = "followed-hashtags"
	case strings.HasPrefix(p, "/tag_"):
		section, timeline = "feed", "tag:"+strings.TrimPrefix(p, "/tag_")
	case p == "/profile":
		section = "profile"
	case p == "/mutes" || p == "/blocks" || p == "/followers" || p == "/following" || p == "/users-list":
		section = "users-list"
	case p == "/search-results":
		section = "search-results"
	case strings.HasPrefix(p, "/statuses/"):
		section = "thread-view"
		threadID = strings.TrimPrefix(p, "/statuses/")
	case strings.HasPrefix(p, "/@"):
		rest := strings.TrimPrefix(p, "/@")
		segs := strings.Split(strings.Trim(rest, "/"), "/")
		if len(segs) == 1 {
			if strings.HasPrefix(segs[0], "id-") {
				section = "profile-view"
				profileID = strings.TrimPrefix(segs[0], "id-")
			} else if acc, err := app.store.GetAccountByUsername(segs[0], ""); err == nil {
				if strings.Contains(r.Header.Get("Accept"), "application/activity+json") || strings.Contains(r.Header.Get("Accept"), "application/ld+json") {
					app.handleActor(w, r, acc.Username)
					return
				}
				section = "profile-view"
				profileID = acc.ID
			}
		} else if len(segs) >= 2 {
			idPart := segs[len(segs)-1]
			if strings.Contains(r.Header.Get("Accept"), "application/activity+json") {
				app.handleStatusNote(w, r, segs[0], idPart)
				return
			}
			section = "thread-view"
			threadID = idPart
		}
	}

	lang := app.detectLang(r)
	uiTheme := app.store.GetOption("ui_theme", "classic")
	if uiTheme != "mastodon" {
		uiTheme = "classic"
	}
	siteTitle := app.store.GetOption("site_title", app.cfg.SiteTitle)
	siteDesc := app.store.GetOption("site_description", "")

	var curUser *Account
	var autoTok string
	if u := app.currentAdminUser(r); u != "" {
		if a, err := app.store.GetAccountByUsername(u, ""); err == nil {
			curUser = a
			// Provide an auto-token for logged-in admin sessions
			tok := randHex(24)
			_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO oauth_tokens (token_hash, client_id, account_id, scopes, created_at) VALUES (?, 'web', ?, 'read write follow', ?)`),
				sha256Hex(tok), a.ID, "")
			autoTok = tok
		}
	}

	partialName := "pages_" + section + ".html"
	var contentBuf bytes.Buffer
	partialData := map[string]any{
		"Lang":    lang,
		"UITheme": uiTheme,
		"Section": section,
	}
	if err := app.tmpl.ExecuteTemplate(&contentBuf, partialName, partialData); err != nil {
		// Fallback to feed
		_ = app.tmpl.ExecuteTemplate(&contentBuf, "pages_feed.html", partialData)
	}

	mustJSON := func(v any) template.JS {
		b, _ := json.Marshal(v)
		return template.JS(b)
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = app.tmpl.ExecuteTemplate(w, "pages_layout.html", map[string]any{
		"Lang":              lang,
		"UITheme":           uiTheme,
		"Version":           appVersion,
		"PageTitle":         siteTitle,
		"SiteTitle":         siteTitle,
		"SiteDesc":          siteDesc,
		"Section":           section,
		"ContentHTML":       template.HTML(contentBuf.String()),
		"LangJSON":          mustJSON(lang),
		"I18nJSON":          template.JS(i18nJSON(lang)),
		"VersionJSON":       mustJSON(appVersion),
		"CurrentUserJSON":   mustJSON(curUser),
		"SectionJSON":       mustJSON(section),
		"TimelineJSON":      mustJSON(timeline),
		"ProfileViewIDJSON": mustJSON(profileID),
		"ThreadIDJSON":      mustJSON(threadID),
		"GiphyKeyJSON":      mustJSON(app.store.GetOption("giphy_api_key", "")),
		"AutoTokenJSON":     mustJSON(autoTok),
	})
}
