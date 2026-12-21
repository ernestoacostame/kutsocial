package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
	_ "modernc.org/sqlite"
)

type Account struct {
	ID           int64   `json:"id,string"`
	Username     string  `json:"username"`
	Acct         string  `json:"acct"`
	Domain       string  `json:"-"`
	Email        string  `json:"-"`
	PasswordHash string  `json:"-"`
	DisplayName  string  `json:"display_name"`
	Note         string  `json:"note"`
	Avatar       string  `json:"avatar"`
	Header       string  `json:"header"`
	URL          string  `json:"url"`
	PublicKey    string  `json:"-"`
	InboxURL     string  `json:"-"`
	CreatedAt    string  `json:"created_at"`
	FollowersCnt int     `json:"followers_count"`
	FollowingCnt int     `json:"following_count"`
	StatusesCnt  int     `json:"statuses_count"`
	Bot                bool    `json:"bot"`
	Locked             bool    `json:"locked"`
	Discoverable       bool    `json:"discoverable"`
	Searchable         bool    `json:"-"`
	Indexable          bool    `json:"-"`
	ShowSource         bool    `json:"-"`
	Role               string  `json:"-"`
	OTPSecret          string  `json:"-"`
	PrivateKey         string  `json:"-"`
	FieldsJSON         string  `json:"-"`
	AlsoKnownAsJSON    string  `json:"-"`
	EmailNotifications bool    `json:"-"`
	SMTPHost           string  `json:"-"`
	SMTPPort           int     `json:"-"`
	SMTPUser           string  `json:"-"`
	SMTPPass           string  `json:"-"`
	SMTPFrom           string  `json:"-"`
	AttributionDomains string  `json:"-"`
	RawAvatar          *string `json:"-"`
}

type Status struct {
	ID               int64   `json:"id,string"`
	URI              string  `json:"uri"`
	URL              string  `json:"url"`
	Content          string  `json:"content"`
	Visibility       string  `json:"visibility"`
	CreatedAt        string  `json:"created_at"`
	Account          Account `json:"account"`
	ReblogsCount     int     `json:"reblogs_count"`
	FavouritesCount  int     `json:"favourites_count"`
	RepliesCount     int     `json:"replies_count"`
	MediaAttachments []any   `json:"media_attachments"`
	Mentions         []any   `json:"mentions"`
	Tags             []any   `json:"tags"`
	Reblog           *Status `json:"reblog"`
	InReplyToID      *string `json:"in_reply_to_id"`
	SpoilerText      string  `json:"spoiler_text"`
	Sensitive        bool    `json:"sensitive"`
	Favourited       bool    `json:"favourited"`
	Bookmarked       bool    `json:"bookmarked"`
	Reblogged        bool    `json:"reblogged"`
}

type optCacheEntry struct {
	val       string
	ok        bool
	expiresAt time.Time
}

type Store struct {
	db       *sql.DB
	driver   string
	domain   string
	optMu    sync.RWMutex
	optCache map[string]optCacheEntry
}

func OpenStore(cfg *Config) (*Store, error) {
	var db *sql.DB
	var err error
	switch cfg.DBDriver {
	case "pgsql":
		dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
			cfg.DBHost, cfg.DBPort, cfg.DBUser, cfg.DBPass, cfg.DBName, cfg.DBSSLMode)
		db, err = sql.Open("postgres", dsn)
	case "mysql":
		dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=false",
			cfg.DBUser, cfg.DBPass, cfg.DBHost, cfg.DBPort, cfg.DBName)
		db, err = sql.Open("mysql", dsn)
	default:
		dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)", cfg.DBPath)
		db, err = sql.Open("sqlite", dsn)
	}
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		return nil, err
	}
	if cfg.DBDriver == "sqlite" {
		db.SetMaxOpenConns(4)
		db.SetMaxIdleConns(4)
	} else {
		db.SetMaxOpenConns(25)
		db.SetMaxIdleConns(10)
		db.SetConnMaxLifetime(5 * time.Minute)
	}
	st := &Store{db: db, driver: cfg.DBDriver, domain: cfg.Domain}
	if err := st.EnsureSchema(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return st, nil
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (s *Store) insertReturningID(q string, args ...any) (int64, error) {
	if s.driver == "pgsql" {
		var id int64
		err := s.db.QueryRow(s.rebind(q+" RETURNING id"), args...).Scan(&id)
		return id, err
	}
	res, err := s.db.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) keyCol() string {
	if s.driver == "pgsql" {
		return `"key"`
	}
	if s.driver == "mysql" {
		return "`key`"
	}
	return "key"
}

func (s *Store) UpsertOption(k, v string) error {
	kc := s.keyCol()
	switch s.driver {
	case "pgsql":
		_, err := s.db.Exec(`INSERT INTO options (`+kc+`, value) VALUES ($1, $2) ON CONFLICT (`+kc+`) DO UPDATE SET value = EXCLUDED.value`, k, v)
		return err
	case "mysql":
		_, err := s.db.Exec(`INSERT INTO options (`+kc+`, value) VALUES (?, ?) ON DUPLICATE KEY UPDATE value = VALUES(value)`, k, v)
		return err
	default:
		_, err := s.db.Exec(`INSERT OR REPLACE INTO options (`+kc+`, value) VALUES (?, ?)`, k, v)
		return err
	}
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) rebind(q string) string {
	if s.driver != "pgsql" {
		return q
	}
	var sb strings.Builder
	idx := 1
	for i := 0; i < len(q); i++ {
		if q[i] == '?' {
			sb.WriteString(fmt.Sprintf("$%d", idx))
			idx++
		} else {
			sb.WriteByte(q[i])
		}
	}
	return sb.String()
}

func (s *Store) GetOption(key, def string) string {
	now := time.Now()
	s.optMu.RLock()
	if s.optCache != nil {
		if ent, exists := s.optCache[key]; exists && now.Before(ent.expiresAt) {
			s.optMu.RUnlock()
			if !ent.ok {
				return def
			}
			return ent.val
		}
	}
	s.optMu.RUnlock()

	var val sql.NullString
	err := s.db.QueryRow(s.rebind(`SELECT value FROM options WHERE `+s.keyCol()+` = ?`), key).Scan(&val)
	ok := err == nil && val.Valid
	s.optMu.Lock()
	if s.optCache == nil {
		s.optCache = make(map[string]optCacheEntry, 16)
	}
	s.optCache[key] = optCacheEntry{val: val.String, ok: ok, expiresAt: now.Add(30 * time.Second)}
	s.optMu.Unlock()
	if !ok {
		return def
	}
	return val.String
}

func (s *Store) InvalidateOptionCache() {
	s.optMu.Lock()
	s.optCache = nil
	s.optMu.Unlock()
}

func (s *Store) formatAccount(a *Account) {
	if a.Domain == "" {
		a.Acct = a.Username
		if a.URL == "" {
			a.URL = fmt.Sprintf("https://%s/@%s", s.domain, a.Username)
		}
	} else {
		a.Acct = a.Username + "@" + a.Domain
		if a.URL == "" {
			a.URL = fmt.Sprintf("https://%s/@%s", a.Domain, a.Username)
		}
	}
	if a.Avatar == "" {
		a.Avatar = fmt.Sprintf("https://%s/favicon.svg", s.domain)
	} else if strings.HasPrefix(a.Avatar, "/") {
		a.Avatar = fmt.Sprintf("https://%s%s", s.domain, a.Avatar)
	}
	if a.Header != "" && strings.HasPrefix(a.Header, "/") {
		a.Header = fmt.Sprintf("https://%s%s", s.domain, a.Header)
	}
}

const accountCols = `id, username, COALESCE(domain,''), COALESCE(email,''), COALESCE(password_hash,''), COALESCE(display_name,username), COALESCE(note,''), COALESCE(avatar,''), COALESCE(header,''), COALESCE(public_key,''), COALESCE(private_key,''), COALESCE(inbox_url,''), created_at, COALESCE(role,'user'), COALESCE(otp_secret,''), COALESCE(fields,'[]'), COALESCE(also_known_as,'[]'), COALESCE(locked,0), COALESCE(discoverable,1), COALESCE(searchable,1), COALESCE(indexable,1), COALESCE(show_source,0), 0 AS bot, COALESCE(followers_count,0), COALESCE(following_count,0), COALESCE(statuses_count,0), COALESCE(email_notifications,0), COALESCE(smtp_host,''), COALESCE(smtp_port,587), COALESCE(smtp_user,''), COALESCE(smtp_pass,''), COALESCE(smtp_from,''), COALESCE(attribution_domains,'')`

func scanAccount(row interface{ Scan(...any) error }) (*Account, error) {
	var a Account
	var createdNull sql.NullString
	var locked, disc, srch, idx, src, bot, emNotif int
	if err := row.Scan(
		&a.ID, &a.Username, &a.Domain, &a.Email, &a.PasswordHash, &a.DisplayName,
		&a.Note, &a.Avatar, &a.Header, &a.PublicKey, &a.PrivateKey, &a.InboxURL,
		&createdNull, &a.Role, &a.OTPSecret, &a.FieldsJSON, &a.AlsoKnownAsJSON,
		&locked, &disc, &srch, &idx, &src, &bot,
		&a.FollowersCnt, &a.FollowingCnt, &a.StatusesCnt,
		&emNotif, &a.SMTPHost, &a.SMTPPort, &a.SMTPUser, &a.SMTPPass, &a.SMTPFrom, &a.AttributionDomains,
	); err != nil {
		return nil, err
	}
	a.CreatedAt = createdNull.String
	a.Locked = locked == 1
	a.Discoverable = disc == 1
	a.Searchable = srch == 1
	a.Indexable = idx == 1
	a.ShowSource = src == 1
	a.Bot = bot == 1
	a.EmailNotifications = emNotif == 1
	return &a, nil
}

func (s *Store) GetAccountByUsername(username, domain string) (*Account, error) {
	username = strings.TrimSpace(username)
	if strings.HasPrefix(username, "@") && domain == "" {
		username = strings.SplitN(strings.TrimPrefix(username, "@"), "@", 2)[0]
	} else {
		username = strings.TrimPrefix(username, "@")
	}
	var row *sql.Row
	if domain == "" {
		row = s.db.QueryRow(s.rebind(`SELECT `+accountCols+` FROM accounts WHERE (LOWER(username) = LOWER(?) OR (email IS NOT NULL AND email != '' AND LOWER(email) = LOWER(?))) AND (domain IS NULL OR domain = '') ORDER BY CASE WHEN password_hash IS NOT NULL AND password_hash != '' THEN 0 ELSE 1 END, id ASC LIMIT 1`), username, username)
	} else {
		row = s.db.QueryRow(s.rebind(`SELECT `+accountCols+` FROM accounts WHERE LOWER(username) = LOWER(?) AND LOWER(domain) = LOWER(?) ORDER BY id ASC LIMIT 1`), username, domain)
	}
	a, err := scanAccount(row)
	if err != nil {
		return nil, err
	}
	s.formatAccount(a)
	return a, nil
}

func (s *Store) GetAccountByID(id int64) (*Account, error) {
	row := s.db.QueryRow(s.rebind(`SELECT `+accountCols+` FROM accounts WHERE id = ?`), id)
	a, err := scanAccount(row)
	if err != nil {
		return nil, err
	}
	s.formatAccount(a)
	return a, nil
}

func (s *Store) GetAccountByToken(bearer string) (*Account, error) {
	token := strings.TrimSpace(strings.TrimPrefix(bearer, "Bearer "))
	if token == "" {
		return nil, sql.ErrNoRows
	}
	var accID int64
	th := sha256Hex(token)
	err := s.db.QueryRow(s.rebind(`SELECT account_id FROM oauth_tokens WHERE token_hash = ? AND revoked_at IS NULL`), th).Scan(&accID)
	if err != nil {
		return nil, err
	}
	return s.GetAccountByID(accID)
}

func (s *Store) GetTimeline(localOnly bool, accountID int64, limit int) ([]Status, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	q := `
		SELECT st.id, st.uri, st.content, COALESCE(st.media_attachments,'[]'), st.visibility, st.created_at,
		       a.id, a.username, COALESCE(a.domain,''), COALESCE(a.display_name,a.username), COALESCE(a.note,''), COALESCE(a.avatar,''), COALESCE(a.header,''), a.created_at
		FROM statuses st
		JOIN accounts a ON a.id = st.account_id
		WHERE st.visibility = 'public'
	`
	var args []any
	if localOnly {
		q += ` AND (a.domain IS NULL OR a.domain = '')`
	}
	if accountID > 0 {
		q += ` AND a.id = ?`
		args = append(args, accountID)
	}
	q += ` ORDER BY st.id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(s.rebind(q), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Status
	for rows.Next() {
		var st Status
		var a Account
		var mediaRaw string
		if err := rows.Scan(&st.ID, &st.URI, &st.Content, &mediaRaw, &st.Visibility, &st.CreatedAt,
			&a.ID, &a.Username, &a.Domain, &a.DisplayName, &a.Note, &a.Avatar, &a.Header, &a.CreatedAt); err != nil {
			continue
		}
		s.formatAccount(&a)
		st.Account = a
		st.URL = fmt.Sprintf("https://%s/@%s/%d", s.domain, a.Username, st.ID)
		st.MediaAttachments = []any{}
		if mediaRaw != "" && mediaRaw != "[]" {
			_ = json.Unmarshal([]byte(mediaRaw), &st.MediaAttachments)
		}
		st.Mentions = []any{}
		st.Tags = []any{}
		out = append(out, st)
	}
	if out == nil {
		out = []Status{}
	}
	return out, nil
}

func (s *Store) CreateStatus(accountID int64, content, visibility string) (*Status, error) {
	if visibility == "" {
		visibility = "public"
	}
	var id int64
	if s.driver == "pgsql" {
		err := s.db.QueryRow(s.rebind(`INSERT INTO statuses (account_id, uri, content, visibility) VALUES (?, 'pending', ?, ?) RETURNING id`),
			accountID, content, visibility).Scan(&id)
		if err != nil {
			return nil, err
		}
	} else {
		res, err := s.db.Exec(`INSERT INTO statuses (account_id, uri, content, visibility) VALUES (?, 'pending', ?, ?)`, accountID, content, visibility)
		if err != nil {
			return nil, err
		}
		id, _ = res.LastInsertId()
	}
	acc, err := s.GetAccountByID(accountID)
	if err != nil {
		return nil, err
	}
	uri := fmt.Sprintf("https://%s/users/%s/statuses/%d", s.domain, acc.Username, id)
	_, _ = s.db.Exec(s.rebind(`UPDATE statuses SET uri = ? WHERE id = ?`), uri, id)
	return &Status{
		ID:               id,
		URI:              uri,
		URL:              fmt.Sprintf("https://%s/@%s/%d", s.domain, acc.Username, id),
		Content:          content,
		Visibility:       visibility,
		Account:          *acc,
		MediaAttachments: []any{},
		Mentions:         []any{},
		Tags:             []any{},
	}, nil
}

func (s *Store) Counts() (users int, statuses int) {
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM accounts WHERE domain IS NULL OR domain = ''`).Scan(&users)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM statuses`).Scan(&statuses)
	return
}
