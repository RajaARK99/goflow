package main

import (
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
)

// This is how an application tests its API: without a network, through the
// same router that serves it.
func TestAPI(t *testing.T) {
	api := newAPI(newMemoryStore(), slog.New(slog.DiscardHandler))
	if err := api.Finalize(); err != nil {
		t.Fatal(err) // conflicts, and schemas that do not fit their types
	}
	for _, tt := range []struct {
		method, target, token, body string
		status                      int
		want                        string
	}{
		{"GET", "/health", "", "", 200, `{"status":"ok"}`},
		{"POST", "/users", "", `{}`, 401, `"code":"unauthenticated"`},
		{"POST", "/users", "t", `{"name":" Ada ","email":"ada@example.com"}`, 201, `{"id":1,"name":"Ada","email":"ada@example.com","role":"member"}`},
		{"POST", "/users", "t", `{"name":"Ada","email":"x"}`, 422, `"message":"Enter a valid email address"`},
		{"GET", "/users/1?expand=true", "t", "", 200, `"name":"Ada"`},
		{"GET", "/users/2", "t", "", 404, `"code":"user_not_found"`},
		{"GET", "/users/x", "t", "", 422, `"in":"path"`},
		{"DELETE", "/users/1", "t", "", 204, ""},
		{"GET", "/openapi.json", "", "", 200, `"openapi":"3.2.1"`},
	} {
		r := httptest.NewRequest(tt.method, tt.target, strings.NewReader(tt.body))
		if tt.body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if tt.token != "" {
			r.Header.Set("Authorization", "Bearer "+tt.token)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.want) {
			t.Errorf("%s %s: %d %s, want %d %s", tt.method, tt.target, w.Code, w.Body, tt.status, tt.want)
		}
	}
}
