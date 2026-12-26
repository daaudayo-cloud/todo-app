package main

import (
	"embed"
	"net/http"
	"os"
	"slices"
	"strings"
)

// 既定で CORS を許可するオリジン（VS Code の Live Server で開いた場合）。
// 環境変数 CORS_ALLOWED_ORIGINS にカンマ区切りで指定すると上書きできます。
const defaultAllowedOrigins = "http://localhost:5500,http://127.0.0.1:5500"

// フロントエンドの3ファイルを、ビルド時に実行ファイルの中へ埋め込みます。
// こうすると render 上でどのフォルダから起動しても、確実に配信できます。
// （埋め込むのはこの3つだけなので、.env やソースコードが公開されることはありません）
//
//go:embed index.html style.css script.js
var frontendFS embed.FS

// registerFrontend はフロントエンドのファイルを配信します。
func registerFrontend(mux *http.ServeMux) {
	files := map[string]string{
		"GET /{$}":       "index.html",
		"GET /style.css": "style.css",
		"GET /script.js": "script.js",
	}
	for pattern, name := range files {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFileFS(w, r, frontendFS, name)
		})
	}
}

// allowedOrigins は CORS を許可するオリジンの一覧を返します。
func allowedOrigins() []string {
	v := os.Getenv("CORS_ALLOWED_ORIGINS")
	if strings.TrimSpace(v) == "" {
		v = defaultAllowedOrigins
	}
	var origins []string
	for _, o := range strings.Split(v, ",") {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			origins = append(origins, o)
		}
	}
	return origins
}

// withCORS は許可したオリジンからのブラウザのリクエストに CORS ヘッダーを付けます。
// プリフライト（OPTIONS）リクエストには、ここで応答します。
func withCORS(origins []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		allowed := origin != "" && slices.Contains(origins, origin)

		w.Header().Add("Vary", "Origin")
		if allowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		}

		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			if allowed {
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
				w.Header().Set("Access-Control-Max-Age", "600")
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
