package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLogin(t *testing.T) {
	api := newAPI([]byte(strings.Repeat("s", 32)), func(name, password string) (User, bool) {
		role := "member"
		if name == "ada" {
			role = "admin"
		}
		return User{name, role}, password == "pw"
	})
	if err := api.Finalize(); err != nil {
		t.Fatal(err)
	}
	send := func(method, target, token, body string, status int, want string) string {
		t.Helper()
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		if api.ServeHTTP(w, r); w.Code != status || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s %s: %d %s, want %d %s", method, target, w.Code, w.Body, status, want)
		}
		return w.Body.String()
	}
	login := func(name string) string {
		var out Token
		json.Unmarshal([]byte(send("POST", "/login", "", `{"name":"`+name+`","password":"pw"}`, 200, "token")), &out)
		return out.Token
	}
	ada, bob := login("ada"), login("bob")
	send("GET", "/hello", "", "", 200, "whoever")
	send("GET", "/hello", ada, "", 200, "Hello, ada")
	send("GET", "/hello", ada+"x", "", 401, "invalid")
	send("GET", "/admin/me", "", "", 401, "unauthenticated")
	send("GET", "/admin/me", bob, "", 403, "forbidden")
	send("GET", "/admin/me", ada, "", 200, "admin")
	for range 3 {
		send("POST", "/login", "", `{"name":"ada","password":"no"}`, 401, "invalid")
	}
	send("POST", "/login", "", `{"name":"ada","password":"no"}`, 429, "rate_limited")
}
