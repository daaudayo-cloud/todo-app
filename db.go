package main

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

// openDB は DATABASE_URL でPostgreSQLに接続します。
//
// SSL（sslmode）の決め方:
//  1. DATABASE_URL に sslmode が書かれていれば、それを使う
//  2. 環境変数 DATABASE_SSLMODE があれば、それを使う
//  3. どちらもなければ、接続先が localhost なら disable、それ以外（render Postgres など）は require
func openDB(ctx context.Context, dsn string) (*sql.DB, error) {
	dsn, err := withSSLMode(dsn, os.Getenv("DATABASE_SSLMODE"))
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// withSSLMode は DSN に sslmode が無ければ追加します。
// postgres://... 形式と key=value 形式の両方に対応します。
func withSSLMode(dsn, override string) (string, error) {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			return "", fmt.Errorf("DATABASE_URL の形式が不正です")
		}
		q := u.Query()
		if q.Get("sslmode") == "" {
			q.Set("sslmode", chooseSSLMode(u.Hostname(), override))
			u.RawQuery = q.Encode()
		}
		return u.String(), nil
	}

	// key=value 形式（例: host=localhost dbname=todo user=postgres）
	if strings.Contains(dsn, "sslmode=") {
		return dsn, nil
	}
	host := ""
	for _, kv := range strings.Fields(dsn) {
		if v, ok := strings.CutPrefix(kv, "host="); ok {
			host = strings.Trim(v, `'"`)
		}
	}
	return dsn + " sslmode=" + chooseSSLMode(host, override), nil
}

func chooseSSLMode(host, override string) string {
	if override != "" {
		return override
	}
	if host == "" || host == "localhost" || strings.HasPrefix(host, "/") {
		return "disable"
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return "disable"
	}
	return "require"
}

// ensureSchema は users・todos テーブルが無ければ作成します（何度実行しても安全）。
// 既に古い形の users テーブルがある場合に備え、認証に必要な列も追加します。
// password 列には平文ではなく bcrypt ハッシュを保存します。
func ensureSchema(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS users (
			id         SERIAL PRIMARY KEY,
			email      TEXT NOT NULL,
			password   TEXT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now()
		);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS email TEXT;
		ALTER TABLE users ADD COLUMN IF NOT EXISTS password TEXT;
		CREATE UNIQUE INDEX IF NOT EXISTS users_email_lower_key ON users (lower(email));

		CREATE TABLE IF NOT EXISTS todos (
			id         SERIAL PRIMARY KEY,
			user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			title      TEXT NOT NULL,
			completed  BOOLEAN NOT NULL DEFAULT false,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now()
		);
		CREATE INDEX IF NOT EXISTS todos_user_id_idx ON todos (user_id);
	`)
	return err
}
