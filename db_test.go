package main

import "testing"

func TestWithSSLMode(t *testing.T) {
	tests := []struct {
		name, dsn, override, want string
	}{
		{"ローカルはSSLなし", "postgres://u:p@localhost:5432/todo", "",
			"postgres://u:p@localhost:5432/todo?sslmode=disable"},
		{"127.0.0.1もSSLなし", "postgres://u:p@127.0.0.1/todo", "",
			"postgres://u:p@127.0.0.1/todo?sslmode=disable"},
		{"render（外部URL）はSSL必須", "postgresql://u:p@dpg-abc123-a.oregon-postgres.render.com/todo", "",
			"postgresql://u:p@dpg-abc123-a.oregon-postgres.render.com/todo?sslmode=require"},
		{"render（内部URL）もSSL必須", "postgresql://u:p@dpg-abc123-a/todo", "",
			"postgresql://u:p@dpg-abc123-a/todo?sslmode=require"},
		{"URLのsslmodeが優先", "postgres://u:p@db.example.com/todo?sslmode=verify-full", "disable",
			"postgres://u:p@db.example.com/todo?sslmode=verify-full"},
		{"DATABASE_SSLMODEで上書き", "postgres://u:p@dpg-abc123-a/todo", "disable",
			"postgres://u:p@dpg-abc123-a/todo?sslmode=disable"},
		{"key=value形式・ローカル", "host=localhost dbname=todo user=postgres", "",
			"host=localhost dbname=todo user=postgres sslmode=disable"},
		{"key=value形式・リモート", "host=db.example.com dbname=todo", "",
			"host=db.example.com dbname=todo sslmode=require"},
		{"key=value形式・指定済み", "host=db.example.com sslmode=disable", "",
			"host=db.example.com sslmode=disable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := withSSLMode(tt.dsn, tt.override)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}
