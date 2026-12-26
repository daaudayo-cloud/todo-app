package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/lib/pq"
)

// Todo は todos テーブルの1行を表します。
type Todo struct {
	ID        int       `json:"id"`
	UserID    int       `json:"user_id"`
	Title     string    `json:"title"`
	Completed bool      `json:"completed"`
	CreatedAt time.Time `json:"created_at"`
}

// createTodoRequest は POST /todos のリクエストボディです。
// user_id はログイン中のユーザー（JWT）から決まるため、ボディでは受け付けません。
type createTodoRequest struct {
	Title string `json:"title"`
}

// updateTodoRequest は PUT /todos/{id} のリクエストボディです。
// 省略された項目は更新しません（少なくとも1項目は必須）。
type updateTodoRequest struct {
	Title     *string `json:"title"`
	Completed *bool   `json:"completed"`
}

type server struct {
	db        *sql.DB
	jwtSecret []byte
}

func main() {
	// ローカルでは .env から読み込む。render では .env が無く、
	// ダッシュボードで設定した環境変数をそのまま使うので、無くてもエラーにしない。
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Fatalf(".env の読み込みに失敗しました: %v", err)
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL が設定されていません")
	}

	secret := os.Getenv("JWT_SECRET")
	if len(secret) < minSecretBytes {
		log.Fatalf("JWT_SECRET を%dバイト以上で設定してください", minSecretBytes)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := openDB(ctx, dsn)
	if err != nil {
		log.Fatalf("DBへの接続に失敗しました: %v", err)
	}
	defer db.Close()
	log.Println("DBに接続しました")

	if err := ensureSchema(ctx, db); err != nil {
		log.Fatalf("テーブルの準備に失敗しました: %v", err)
	}

	s := &server{db: db, jwtSecret: []byte(secret)}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/register", s.register)
	mux.HandleFunc("POST /auth/login", s.login)
	mux.HandleFunc("GET /todos", s.requireAuth(s.listTodos))
	mux.HandleFunc("POST /todos", s.requireAuth(s.createTodo))
	mux.HandleFunc("PUT /todos/{id}", s.requireAuth(s.updateTodo))
	mux.HandleFunc("DELETE /todos/{id}", s.requireAuth(s.deleteTodo))
	registerFrontend(mux)

	origins := allowedOrigins()
	// render は環境変数 PORT で待ち受けるポートを指定する。未設定なら 8080。
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	addr := ":" + port
	log.Printf("Server starting on http://localhost%s", addr)
	log.Printf("CORSを許可するオリジン: %s", strings.Join(origins, ", "))
	if err := http.ListenAndServe(addr, withCORS(origins, mux)); err != nil {
		log.Fatal(err)
	}
}

// GET /todos : ログイン中ユーザーのToDo一覧の取得
func (s *server) listTodos(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(),
		`SELECT id, user_id, title, completed, created_at FROM todos
		  WHERE user_id = $1 ORDER BY id`, userIDFrom(r.Context()))
	if err != nil {
		internalError(w, err)
		return
	}
	defer rows.Close()

	todos := []Todo{}
	for rows.Next() {
		var t Todo
		if err := rows.Scan(&t.ID, &t.UserID, &t.Title, &t.Completed, &t.CreatedAt); err != nil {
			internalError(w, err)
			return
		}
		todos = append(todos, t)
	}
	if err := rows.Err(); err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, todos)
}

// POST /todos : ToDoの新規作成
func (s *server) createTodo(w http.ResponseWriter, r *http.Request) {
	var req createTodoRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		writeError(w, http.StatusBadRequest, "title は必須です")
		return
	}
	var t Todo
	err := s.db.QueryRowContext(r.Context(),
		`INSERT INTO todos (user_id, title) VALUES ($1, $2)
		 RETURNING id, user_id, title, completed, created_at`,
		userIDFrom(r.Context()), req.Title,
	).Scan(&t.ID, &t.UserID, &t.Title, &t.Completed, &t.CreatedAt)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23503" { // foreign_key_violation（削除済みユーザーのトークン等）
			writeError(w, http.StatusUnauthorized, "ユーザーが存在しません。再度ログインしてください")
			return
		}
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

// PUT /todos/{id} : ToDoの更新（タイトル、完了状態）
func (s *server) updateTodo(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req updateTodoRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Title == nil && req.Completed == nil {
		writeError(w, http.StatusBadRequest, "title または completed を指定してください")
		return
	}
	if req.Title != nil {
		trimmed := strings.TrimSpace(*req.Title)
		if trimmed == "" {
			writeError(w, http.StatusBadRequest, "title を空にすることはできません")
			return
		}
		req.Title = &trimmed
	}

	var t Todo
	err := s.db.QueryRowContext(r.Context(),
		`UPDATE todos
		    SET title = COALESCE($1, title),
		        completed = COALESCE($2, completed)
		  WHERE id = $3 AND user_id = $4
		  RETURNING id, user_id, title, completed, created_at`,
		req.Title, req.Completed, id, userIDFrom(r.Context()),
	).Scan(&t.ID, &t.UserID, &t.Title, &t.Completed, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "ToDoが見つかりません")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// DELETE /todos/{id} : ToDoの削除
func (s *server) deleteTodo(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM todos WHERE id = $1 AND user_id = $2`, id, userIDFrom(r.Context()))
	if err != nil {
		internalError(w, err)
		return
	}
	n, err := res.RowsAffected()
	if err != nil {
		internalError(w, err)
		return
	}
	if n == 0 {
		writeError(w, http.StatusNotFound, "ToDoが見つかりません")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- ヘルパー ----

func parseID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "id が不正です")
		return 0, false
	}
	return id, true
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errors.New("リクエストボディのJSONが不正です")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("レスポンスの書き込みに失敗しました: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func internalError(w http.ResponseWriter, err error) {
	log.Printf("internal error: %v", err)
	writeError(w, http.StatusInternalServerError, "サーバー内部でエラーが発生しました")
}
