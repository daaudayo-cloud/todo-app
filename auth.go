package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/lib/pq"
	"golang.org/x/crypto/bcrypt"
)

const (
	tokenTTL          = 24 * time.Hour
	minPasswordLength = 8
	maxPasswordBytes  = 72 // bcrypt が扱える上限
	minSecretBytes    = 32
)

// dummyHash はユーザーが存在しない場合にも bcrypt の比較を行い、
// 応答時間の差からメールアドレスの登録有無が推測されるのを防ぐためのものです。
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy-password-for-timing"), bcrypt.DefaultCost)

// User は users テーブルの1行（公開してよい項目のみ）を表します。
type User struct {
	ID    int    `json:"id"`
	Email string `json:"email"`
}

// credentialsRequest は会員登録・ログインのリクエストボディです。
type credentialsRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type loginResponse struct {
	Token     string `json:"token"`
	TokenType string `json:"token_type"`
	ExpiresIn int    `json:"expires_in"` // 秒
}

// claims は JWT に含める内容です。
type claims struct {
	UserID int `json:"user_id"`
	jwt.RegisteredClaims
}

type ctxKey struct{}

// ensureAuthSchema は認証に必要なカラムを users テーブルに用意します（何度実行しても安全）。
// password カラムには平文ではなく bcrypt ハッシュを保存します。
func ensureAuthSchema(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
		ALTER TABLE users ADD COLUMN IF NOT EXISTS email TEXT;
		ALTER TABLE users ADD COLUMN IF NOT EXISTS password TEXT;
		CREATE UNIQUE INDEX IF NOT EXISTS users_email_lower_key ON users (lower(email));
	`)
	return err
}

// POST /auth/register : 会員登録
func (s *server) register(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	email, ok := normalizeEmail(req.Email)
	if !ok {
		writeError(w, http.StatusBadRequest, "email の形式が不正です")
		return
	}
	if len([]rune(req.Password)) < minPasswordLength {
		writeError(w, http.StatusBadRequest, "password は8文字以上にしてください")
		return
	}
	if len(req.Password) > maxPasswordBytes {
		writeError(w, http.StatusBadRequest, "password が長すぎます（72バイト以内）")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		internalError(w, err)
		return
	}

	var u User
	err = s.db.QueryRowContext(r.Context(),
		`INSERT INTO users (email, password) VALUES ($1, $2) RETURNING id, email`,
		email, string(hash),
	).Scan(&u.ID, &u.Email)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" { // unique_violation
			writeError(w, http.StatusConflict, "このメールアドレスは既に登録されています")
			return
		}
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

// POST /auth/login : ログイン（JWTを発行）
func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	email, _ := normalizeEmail(req.Email)

	var (
		userID int
		hash   sql.NullString
	)
	err := s.db.QueryRowContext(r.Context(),
		`SELECT id, password FROM users WHERE lower(email) = $1`, email,
	).Scan(&userID, &hash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		internalError(w, err)
		return
	}

	found := err == nil && hash.Valid
	compareTo := dummyHash
	if found {
		compareTo = []byte(hash.String)
	}
	if bcrypt.CompareHashAndPassword(compareTo, []byte(req.Password)) != nil || !found {
		writeError(w, http.StatusUnauthorized, "メールアドレスまたはパスワードが正しくありません")
		return
	}

	now := time.Now()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		UserID: userID,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.Itoa(userID),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(tokenTTL)),
		},
	}).SignedString(s.jwtSecret)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, loginResponse{
		Token:     token,
		TokenType: "Bearer",
		ExpiresIn: int(tokenTTL.Seconds()),
	})
}

// requireAuth は Authorization: Bearer <JWT> を検証し、user_id をコンテキストに入れます。
func (s *server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		tokenStr, ok := strings.CutPrefix(auth, "Bearer ")
		if !ok || strings.TrimSpace(tokenStr) == "" {
			w.Header().Set("WWW-Authenticate", `Bearer`)
			writeError(w, http.StatusUnauthorized, "ログインが必要です")
			return
		}

		var c claims
		_, err := jwt.ParseWithClaims(strings.TrimSpace(tokenStr), &c,
			func(*jwt.Token) (any, error) { return s.jwtSecret, nil },
			jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
			jwt.WithExpirationRequired(),
		)
		if err != nil || c.UserID <= 0 {
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			writeError(w, http.StatusUnauthorized, "トークンが無効か、有効期限が切れています")
			return
		}

		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, c.UserID)))
	}
}

// userIDFrom は requireAuth が設定した user_id を取り出します。
func userIDFrom(ctx context.Context) int {
	id, _ := ctx.Value(ctxKey{}).(int)
	return id
}

func normalizeEmail(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s || len(s) > 254 {
		return s, false
	}
	return s, true
}
