package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	proxyCGNAT       = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}
	proxyThisNetwork = &net.IPNet{IP: net.IPv4(0, 0, 0, 0), Mask: net.CIDRMask(8, 32)}
	errBlockedProxy  = errors.New("blocked proxy target")
	allowedProxyMIME = map[string]bool{
		"image/jpeg": true, "image/png": true, "image/gif": true,
		"image/webp": true, "image/avif": true,
		"video/mp4": true, "video/webm": true,
		"audio/mpeg": true, "audio/ogg": true, "audio/wav": true,
	}
)

func isBlockedProxyIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
		if proxyThisNetwork.Contains(ip) || proxyCGNAT.Contains(ip) {
			return true
		}
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified()
}

func validateProxyURL(ctx context.Context, rawURL string) (*url.URL, error) {
	u, err := url.Parse(rawURL)
	if rawURL == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, errBlockedProxy
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return nil, errBlockedProxy
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedProxyIP(ip) {
			return nil, errBlockedProxy
		}
		return u, nil
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, errBlockedProxy
	}
	for _, ia := range ips {
		if isBlockedProxyIP(ia.IP) {
			return nil, errBlockedProxy
		}
	}
	return u, nil
}

func newSafeProxyClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, errBlockedProxy
			}
			if ip := net.ParseIP(host); ip != nil {
				if isBlockedProxyIP(ip) {
					return nil, errBlockedProxy
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, errBlockedProxy
			}
			for _, ia := range ips {
				if isBlockedProxyIP(ia.IP) {
					return nil, errBlockedProxy
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}
	return &http.Client{
		Timeout:   8 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errBlockedProxy
			}
			_, err := validateProxyURL(req.Context(), req.URL.String())
			return err
		},
	}
}

func (app *App) handleParityAPI(w http.ResponseWriter, r *http.Request) bool {
	p := r.URL.Path
	var acc *Account
	if tok := app.extractBearer(r); tok != "" {
		if a, err := app.store.GetAccountByToken(tok); err == nil {
			acc = a
		}
	}

	switch {
	case p == "/api/v1/mutes" && r.Method == http.MethodGet:
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return true
		}
		rows, err := app.store.db.Query(app.store.rebind(`SELECT a.id, a.username, COALESCE(a.domain,''), COALESCE(a.display_name,''), COALESCE(a.acct,''), COALESCE(a.avatar,'') FROM mutes m JOIN accounts a ON a.id = m.target_account_id WHERE m.account_id = ? ORDER BY m.id DESC`), acc.ID)
		out := []map[string]any{}
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var id int64
				var un, dom, dn, acct, av string
				if rows.Scan(&id, &un, &dom, &dn, &acct, &av) == nil {
					if acct == "" {
						acct = un
					}
					out = append(out, map[string]any{"id": strconv.FormatInt(id, 10), "username": un, "acct": acct, "display_name": dn, "avatar": av})
				}
			}
		}
		writeJSON(w, http.StatusOK, out)
		return true

	case p == "/api/v1/blocks" && r.Method == http.MethodGet:
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return true
		}
		rows, err := app.store.db.Query(app.store.rebind(`SELECT a.id, a.username, COALESCE(a.domain,''), COALESCE(a.display_name,''), COALESCE(a.acct,''), COALESCE(a.avatar,'') FROM blocks b JOIN accounts a ON a.id = b.target_account_id WHERE b.account_id = ? ORDER BY b.id DESC`), acc.ID)
		out := []map[string]any{}
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var id int64
				var un, dom, dn, acct, av string
				if rows.Scan(&id, &un, &dom, &dn, &acct, &av) == nil {
					if acct == "" {
						acct = un
					}
					out = append(out, map[string]any{"id": strconv.FormatInt(id, 10), "username": un, "acct": acct, "display_name": dn, "avatar": av})
				}
			}
		}
		writeJSON(w, http.StatusOK, out)
		return true

	case p == "/api/v1/domain_blocks":
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return true
		}
		switch r.Method {
		case http.MethodGet:
			rows, err := app.store.db.Query(app.store.rebind(`SELECT domain FROM domain_blocks WHERE account_id = ? ORDER BY id DESC`), acc.ID)
			out := []string{}
			if err == nil {
				defer rows.Close()
				for rows.Next() {
					var d string
					if rows.Scan(&d) == nil {
						out = append(out, d)
					}
				}
			}
			writeJSON(w, http.StatusOK, out)
		case http.MethodPost:
			params := app.readBodyParams(r)
			dom := strings.ToLower(strings.TrimSpace(params["domain"]))
			if dom != "" {
				_, _ = app.store.db.Exec(app.store.rebind(`INSERT INTO domain_blocks (account_id, domain, created_at) VALUES (?, ?, ?)`), acc.ID, dom, time.Now().UTC().Format(time.RFC3339))
			}
			writeJSON(w, http.StatusOK, map[string]any{})
		case http.MethodDelete:
			params := app.readBodyParams(r)
			dom := strings.ToLower(strings.TrimSpace(params["domain"]))
			if dom == "" {
				dom = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
			}
			if dom != "" {
				_, _ = app.store.db.Exec(app.store.rebind(`DELETE FROM domain_blocks WHERE account_id = ? AND domain = ?`), acc.ID, dom)
			}
			writeJSON(w, http.StatusOK, map[string]any{})
		}
		return true

	case p == "/api/v1/follows/resend_pending" && r.Method == http.MethodPost:
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return true
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "resent": 0})
		return true

	case p == "/api/proxy" && r.Method == http.MethodGet:
		rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
		w.Header().Set("Content-Security-Policy", "sandbox")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if _, err := validateProxyURL(r.Context(), rawURL); err != nil {
			http.Error(w, "Invalid or blocked URL", http.StatusBadRequest)
			return true
		}
		client := newSafeProxyClient()
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, rawURL, nil)
		if err != nil {
			http.Error(w, "Invalid URL", http.StatusBadRequest)
			return true
		}
		req.Header.Set("User-Agent", "KutSocial/1.0")
		resp, err := client.Do(req)
		if err != nil {
			if errors.Is(err, errBlockedProxy) {
				http.Error(w, "Invalid or blocked URL", http.StatusBadRequest)
				return true
			}
			http.Error(w, "Upstream error", http.StatusBadGateway)
			return true
		}
		defer resp.Body.Close()
		mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		mediaType = strings.ToLower(strings.TrimSpace(mediaType))
		if !allowedProxyMIME[mediaType] {
			http.Error(w, "Unsupported media type", http.StatusUnsupportedMediaType)
			return true
		}
		w.Header().Set("Content-Type", mediaType)
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, io.LimitReader(resp.Body, 10<<20))
		return true

	case p == "/api/v2/notifications/policy" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"for_not_following":      "accept",
			"for_not_followers":      "accept",
			"for_new_accounts":       "accept",
			"for_private_mentions":   "accept",
			"for_limited_accounts":   "accept",
			"summary":                map[string]int{"pending_requests_count": 0, "pending_notifications_count": 0},
		})
		return true

	case p == "/api/v1/push/subscription":
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return true
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Record not found"})
		case http.MethodPost, http.MethodPut:
			params := app.readBodyParams(r)
			ep := params["subscription[endpoint]"]
			if ep == "" {
				ep = params["endpoint"]
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"id":        "1",
				"endpoint":  ep,
				"alerts":    map[string]bool{"mention": true, "status": true, "reblog": true, "follow": true, "favourite": true},
				"server_key": "",
			})
		case http.MethodDelete:
			writeJSON(w, http.StatusOK, map[string]any{})
		}
		return true

	case p == "/api/v1/timelines/catchup" && r.Method == http.MethodGet:
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return true
		}
		items, _ := app.store.GetTimeline(false, acc.ID, 40)
		writeJSON(w, http.StatusOK, items)
		return true

	case strings.HasPrefix(p, "/api/v1/timelines/list/") && r.Method == http.MethodGet:
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return true
		}
		listID := strings.TrimPrefix(p, "/api/v1/timelines/list/")
		rows, err := app.store.db.Query(app.store.rebind(`SELECT s.id, s.uri, s.content, s.visibility, s.created_at, a.id, a.username, COALESCE(a.acct,''), COALESCE(a.display_name,''), COALESCE(a.avatar,'') FROM statuses s JOIN accounts a ON a.id = s.account_id JOIN list_accounts la ON la.account_id = a.id WHERE la.list_id = ? ORDER BY s.id DESC LIMIT 40`), listID)
		out := []map[string]any{}
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var sid, aid int64
				var uri, content, vis, created, un, acct, dn, av string
				if rows.Scan(&sid, &uri, &content, &vis, &created, &aid, &un, &acct, &dn, &av) == nil {
					if acct == "" {
						acct = un
					}
					out = append(out, map[string]any{
						"id":         strconv.FormatInt(sid, 10),
						"uri":        uri,
						"content":    content,
						"visibility": vis,
						"created_at": created,
						"account":    map[string]any{"id": strconv.FormatInt(aid, 10), "username": un, "acct": acct, "display_name": dn, "avatar": av},
					})
				}
			}
		}
		writeJSON(w, http.StatusOK, out)
		return true

	case p == "/api/v1/statuses/resolve" && r.Method == http.MethodGet:
		q := strings.TrimSpace(r.URL.Query().Get("url"))
		if q == "" {
			q = strings.TrimSpace(r.URL.Query().Get("uri"))
		}
		if q == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Missing url"})
			return true
		}
		var sid int64
		err := app.store.db.QueryRow(app.store.rebind(`SELECT id FROM statuses WHERE uri = ? OR url = ? LIMIT 1`), q, q).Scan(&sid)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Record not found"})
			return true
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": strconv.FormatInt(sid, 10), "uri": q})
		return true

	case strings.HasPrefix(p, "/api/v1/export/") && r.Method == http.MethodGet:
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return true
		}
		kind := strings.TrimPrefix(p, "/api/v1/export/")
		if kind == "posts" {
			items, _ := app.store.GetTimeline(true, acc.ID, 500)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="kutsocial-posts.json"`)
			_ = json.NewEncoder(w).Encode(items)
			return true
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="kutsocial-`+kind+`.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"Account address", "Show boosts", "Notify on new posts", "Languages"})
		cw.Flush()
		return true

	case p == "/api/v1/import" && r.Method == http.MethodPost:
		if acc == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return true
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "imported": 0})
		return true

	case p == "/api/v1/queue/process" && r.Method == http.MethodPost:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "processed": 0})
		return true
	}

	return false
}
