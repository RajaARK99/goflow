package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreateTask(t *testing.T) {
	api := newAPI()
	if err := api.Finalize(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/tasks", strings.NewReader(`{"title":"Write docs"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Errorf("status %d: %s", w.Code, w.Body)
	}
}

func TestAPI(t *testing.T) {
	api := newAPI()
	if err := api.Finalize(); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		method, target, body string
		status               int
		want                 string
	}{
		{"POST", "/tasks", `{"title":"Write docs"}`, 201, `{"id":1,"title":"Write docs","priority":3,"done":false}`},
		{"GET", "/tasks/1", "", 200, `{"id":1,"title":"Write docs","priority":3,"done":false}`},
		{"POST", "/tasks", `{"title":"x","priority":9}`, 422, "Title is too short"},
		{"GET", "/tasks/7", "", 404, "task_not_found"},
	} {
		r := httptest.NewRequest(tt.method, tt.target, strings.NewReader(tt.body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.want) {
			t.Errorf("%s %s: %d %s, want %d %s", tt.method, tt.target, w.Code, w.Body, tt.status, tt.want)
		}
	}
}
