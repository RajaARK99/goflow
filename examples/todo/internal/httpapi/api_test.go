package httpapi

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"example.com/todo-api/internal/config"
	"example.com/todo-api/internal/todo"
)

var testConfig = config.Config{
	JWTSecret:   []byte("a-secret-for-tests-with-32-bytes!"),
	JWTIssuer:   "test",
	JWTAudience: "test",
}

// fakeStore has one todo, which belongs to ada.
type fakeStore struct{ todo.Store }

func (fakeStore) Create(_ context.Context, _ string, in todo.New) (todo.Todo, error) {
	return todo.Todo{ID: 1, Title: in.Title}, nil
}

func (fakeStore) Get(_ context.Context, owner string, id int64) (todo.Todo, error) {
	if owner != "ada" || id != 1 {
		return todo.Todo{}, todo.ErrNotFound
	}
	return todo.Todo{ID: 1, Title: "Write docs"}, nil
}

func token(t *testing.T, user string) string {
	t.Helper()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": testConfig.JWTIssuer, "aud": testConfig.JWTAudience, "sub": user,
		"exp": time.Now().Add(time.Minute).Unix(),
	}).SignedString(testConfig.JWTSecret)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func TestTodos(t *testing.T) {
	api := New(Deps{Config: testConfig, Log: slog.New(slog.DiscardHandler), Todos: fakeStore{}})
	if err := api.Finalize(); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name, user, method, path, body string
		status                         int
		want                           string
	}{
		{"create", "ada", "POST", "/v1/todos", `{"title":" Write docs "}`, 201, `"title":"Write docs"`},
		{"empty title", "ada", "POST", "/v1/todos", `{"title":" "}`, 422, "Enter a title"},
		{"get", "ada", "GET", "/v1/todos/1", "", 200, `"id":1`},
		{"todo of another user", "bob", "GET", "/v1/todos/1", "", 404, "todo_not_found"},
		{"no changes", "ada", "PATCH", "/v1/todos/1", `{}`, 422, "Change at least one field"},
		{"not signed in", "", "GET", "/v1/todos/1", "", 401, "unauthenticated"},
		{"API reference", "", "GET", "/docs", "", 200, "Scalar"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			if tt.body != "" {
				r.Header.Set("Content-Type", "application/json")
			}
			if tt.user != "" {
				r.Header.Set("Authorization", "Bearer "+token(t, tt.user))
			}
			w := httptest.NewRecorder()
			api.ServeHTTP(w, r)
			if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.want) {
				t.Errorf("got %d %s, want %d with %s", w.Code, w.Body, tt.status, tt.want)
			}
		})
	}
}
