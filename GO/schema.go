package main

import (
	"fmt"
	"strings"
)

func (s *Store) EnsureSchema() error {
	pk := "INTEGER PRIMARY KEY AUTOINCREMENT"
	txt := "TEXT"
	ts := "TEXT"
	if s.driver == "pgsql" {
		pk = "SERIAL PRIMARY KEY"
	} else if s.driver == "mysql" {
		pk = "INT AUTO_INCREMENT PRIMARY KEY"
		txt = "VARCHAR(255)"
		ts = "VARCHAR(64)"
	}

	ddl := []string{
		`CREATE TABLE IF NOT EXISTS options (
			` + "`key`" + ` ` + txt + ` PRIMARY KEY,
			value TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS accounts (
			id ` + pk + `,
			username VARCHAR(191) NOT NULL,
			domain VARCHAR(191) DEFAULT NULL,
			email VARCHAR(191) DEFAULT NULL,
			password_hash TEXT DEFAULT NULL,
			display_name VARCHAR(191) DEFAULT '',
			note TEXT DEFAULT '',
			avatar TEXT DEFAULT '',
			header TEXT DEFAULT '',
			avatar_description TEXT DEFAULT '',
			header_description TEXT DEFAULT '',
			public_key TEXT DEFAULT '',
			private_key TEXT DEFAULT '',
			inbox_url TEXT DEFAULT '',
			url TEXT DEFAULT '',
			fields TEXT DEFAULT '[]',
			emojis TEXT DEFAULT '[]',
			role VARCHAR(32) DEFAULT 'user',
			otp_secret VARCHAR(128) DEFAULT '',
			locked INTEGER DEFAULT 0,
			discoverable INTEGER DEFAULT 1,
			searchable INTEGER DEFAULT 1,
			indexable INTEGER DEFAULT 1,
			show_source INTEGER DEFAULT 0,
			bot INTEGER DEFAULT 0,
			followers_count INTEGER DEFAULT 0,
			following_count INTEGER DEFAULT 0,
			statuses_count INTEGER DEFAULT 0,
			email_notifications INTEGER DEFAULT 0,
			smtp_host VARCHAR(191) DEFAULT '',
			smtp_port INTEGER DEFAULT 587,
			smtp_user VARCHAR(191) DEFAULT '',
			smtp_pass TEXT DEFAULT '',
			smtp_from VARCHAR(191) DEFAULT '',
			attribution_domains TEXT DEFAULT '',
			notifications_read_at ` + ts + ` DEFAULT '',
			also_known_as TEXT DEFAULT '[]',
			statuses_last_fetched_at ` + ts + ` DEFAULT '',
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS statuses (
			id ` + pk + `,
			account_id INTEGER NOT NULL,
			uri VARCHAR(512) DEFAULT '',
			url VARCHAR(512) DEFAULT '',
			content TEXT NOT NULL,
			visibility VARCHAR(32) DEFAULT 'public',
			in_reply_to_id INTEGER DEFAULT NULL,
			in_reply_to_url VARCHAR(512) DEFAULT '',
			in_reply_to_account_id INTEGER DEFAULT NULL,
			reblog_of_id INTEGER DEFAULT NULL,
			sensitive INTEGER DEFAULT 0,
			spoiler_text TEXT DEFAULT '',
			media_attachments TEXT DEFAULT '[]',
			language VARCHAR(16) DEFAULT 'es',
			card TEXT DEFAULT '',
			emojis TEXT DEFAULT '[]',
			idempotency_key VARCHAR(191) DEFAULT '',
			is_profile_fetch INTEGER DEFAULT 0,
			edited_at ` + ts + ` DEFAULT '',
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS follows (
			id ` + pk + `,
			account_id INTEGER NOT NULL,
			target_account_id INTEGER NOT NULL,
			status VARCHAR(32) DEFAULT 'accepted',
			exclusive_replies INTEGER DEFAULT 0,
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS notifications (
			id ` + pk + `,
			account_id INTEGER NOT NULL,
			from_account_id INTEGER NOT NULL,
			type VARCHAR(32) NOT NULL,
			status_id INTEGER DEFAULT NULL,
			is_read INTEGER DEFAULT 0,
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS dismissed_notifications (
			account_id INTEGER NOT NULL,
			notification_id INTEGER NOT NULL,
			PRIMARY KEY (account_id, notification_id)
		)`,
		`CREATE TABLE IF NOT EXISTS mentions (
			id ` + pk + `,
			status_id INTEGER NOT NULL,
			account_id INTEGER NOT NULL,
			username VARCHAR(191) DEFAULT '',
			acct VARCHAR(255) DEFAULT '',
			url VARCHAR(512) DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS status_hashtags (
			status_id INTEGER NOT NULL,
			hashtag VARCHAR(191) NOT NULL,
			PRIMARY KEY (status_id, hashtag)
		)`,
		`CREATE TABLE IF NOT EXISTS polls (
			id ` + pk + `,
			status_id INTEGER NOT NULL,
			options TEXT NOT NULL,
			multiple INTEGER DEFAULT 0,
			expires_at ` + ts + ` DEFAULT '',
			votes_count INTEGER DEFAULT 0,
			voters_count INTEGER DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS poll_votes (
			id ` + pk + `,
			poll_id INTEGER NOT NULL,
			account_id INTEGER NOT NULL,
			choice INTEGER NOT NULL,
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS lists (
			id ` + pk + `,
			account_id INTEGER NOT NULL,
			title VARCHAR(191) NOT NULL,
			replies_policy VARCHAR(32) DEFAULT 'list',
			exclusive INTEGER DEFAULT 0,
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS list_accounts (
			list_id INTEGER NOT NULL,
			account_id INTEGER NOT NULL,
			PRIMARY KEY (list_id, account_id)
		)`,
		`CREATE TABLE IF NOT EXISTS collections (
			id ` + pk + `,
			account_id INTEGER NOT NULL,
			title VARCHAR(191) NOT NULL,
			description TEXT DEFAULT '',
			is_public INTEGER DEFAULT 1,
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS collection_accounts (
			collection_id INTEGER NOT NULL,
			account_id INTEGER NOT NULL,
			PRIMARY KEY (collection_id, account_id)
		)`,
		`CREATE TABLE IF NOT EXISTS followed_hashtags (
			account_id INTEGER NOT NULL,
			name VARCHAR(191) NOT NULL,
			created_at ` + ts + ` DEFAULT '',
			PRIMARY KEY (account_id, name)
		)`,
		`CREATE TABLE IF NOT EXISTS web_push_subscriptions (
			id ` + pk + `,
			account_id INTEGER NOT NULL,
			endpoint TEXT NOT NULL,
			p256dh TEXT DEFAULT '',
			auth TEXT DEFAULT '',
			alerts TEXT DEFAULT '{}',
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS reports (
			id ` + pk + `,
			account_id INTEGER NOT NULL,
			target_account_id INTEGER NOT NULL,
			status_ids TEXT DEFAULT '[]',
			category VARCHAR(64) DEFAULT 'other',
			comment TEXT DEFAULT '',
			status VARCHAR(32) DEFAULT 'pending',
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS admin_sessions (
			id ` + pk + `,
			account_id INTEGER NOT NULL,
			selector VARCHAR(128) NOT NULL,
			validator_hash VARCHAR(255) NOT NULL,
			expires_at ` + ts + ` NOT NULL,
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS oauth_apps (
			id ` + pk + `,
			client_name VARCHAR(191) NOT NULL,
			client_id VARCHAR(191) NOT NULL,
			client_secret_hash VARCHAR(255) NOT NULL,
			redirect_uris TEXT DEFAULT 'urn:ietf:wg:oauth:2.0:oob',
			scopes TEXT DEFAULT 'read write follow',
			website TEXT DEFAULT '',
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS oauth_codes (
			id ` + pk + `,
			code VARCHAR(191) NOT NULL,
			client_id VARCHAR(191) NOT NULL,
			account_id INTEGER NOT NULL,
			redirect_uri TEXT DEFAULT '',
			scopes TEXT DEFAULT 'read write follow',
			expires_at ` + ts + ` NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS oauth_tokens (
			id ` + pk + `,
			token_hash VARCHAR(255) NOT NULL,
			client_id VARCHAR(191) DEFAULT '',
			account_id INTEGER NOT NULL,
			scopes TEXT DEFAULT 'read write follow',
			expires_at ` + ts + ` DEFAULT '',
			revoked_at ` + ts + ` DEFAULT '',
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS favourites (
			account_id INTEGER NOT NULL,
			status_id INTEGER NOT NULL,
			created_at ` + ts + ` DEFAULT '',
			PRIMARY KEY (account_id, status_id)
		)`,
		`CREATE TABLE IF NOT EXISTS bookmarks (
			account_id INTEGER NOT NULL,
			status_id INTEGER NOT NULL,
			created_at ` + ts + ` DEFAULT '',
			PRIMARY KEY (account_id, status_id)
		)`,
		`CREATE TABLE IF NOT EXISTS reblogs (
			id ` + pk + `,
			account_id INTEGER NOT NULL,
			status_id INTEGER NOT NULL,
			uri VARCHAR(512) DEFAULT '',
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS user_mutes (
			account_id INTEGER NOT NULL,
			target_account_id INTEGER NOT NULL,
			notifications INTEGER DEFAULT 1,
			created_at ` + ts + ` DEFAULT '',
			PRIMARY KEY (account_id, target_account_id)
		)`,
		`CREATE TABLE IF NOT EXISTS user_blocks (
			account_id INTEGER NOT NULL,
			target_account_id INTEGER NOT NULL,
			created_at ` + ts + ` DEFAULT '',
			PRIMARY KEY (account_id, target_account_id)
		)`,
		`CREATE TABLE IF NOT EXISTS moderation_blocks (
			id ` + pk + `,
			type VARCHAR(64) NOT NULL DEFAULT 'domain',
			target VARCHAR(255) NOT NULL,
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS relays (
			id ` + pk + `,
			inbox_url VARCHAR(512) NOT NULL,
			status VARCHAR(32) DEFAULT 'pending',
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS jobs (
			id ` + pk + `,
			activity_type VARCHAR(64) NOT NULL DEFAULT 'Create',
			inbox_url VARCHAR(512) NOT NULL,
			payload TEXT NOT NULL,
			attempts INTEGER DEFAULT 0,
			status VARCHAR(32) DEFAULT 'pending',
			last_error TEXT DEFAULT '',
			next_attempt ` + ts + ` DEFAULT '',
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS markers (
			account_id INTEGER NOT NULL,
			timeline VARCHAR(64) NOT NULL,
			last_read_id VARCHAR(64) NOT NULL,
			version INTEGER DEFAULT 1,
			updated_at ` + ts + ` DEFAULT '',
			PRIMARY KEY (account_id, timeline)
		)`,
		`CREATE TABLE IF NOT EXISTS status_edits (
			id ` + pk + `,
			status_id INTEGER NOT NULL,
			content TEXT NOT NULL,
			spoiler_text TEXT DEFAULT '',
			sensitive INTEGER DEFAULT 0,
			media_attachments TEXT DEFAULT '[]',
			created_at ` + ts + ` DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS updates (
			id ` + pk + `,
			from_version VARCHAR(64) DEFAULT '',
			to_version VARCHAR(64) DEFAULT '',
			status VARCHAR(32) DEFAULT 'applied',
			backup_path TEXT DEFAULT '',
			created_at ` + ts + ` DEFAULT ''
		)`,
	}

	for _, q := range ddl {
		if s.driver == "pgsql" {
			q = strings.ReplaceAll(q, "`key`", `"key"`)
		} else if s.driver == "sqlite" {
			q = strings.ReplaceAll(q, "`key`", `key`)
		}
		if _, err := s.db.Exec(q); err != nil {
			return fmt.Errorf("schema error (%s): %w", s.driver, err)
		}
	}
	for _, idx := range []string{
		`CREATE INDEX IF NOT EXISTS idx_notifications_acc_id ON notifications(account_id, id DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_follows_target_status ON follows(target_account_id, status)`,
		`CREATE INDEX IF NOT EXISTS idx_oauth_tokens_hash ON oauth_tokens(token_hash)`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_status_id ON jobs(status, id)`,
	} {
		_, _ = s.db.Exec(idx)
	}
	return nil
}
