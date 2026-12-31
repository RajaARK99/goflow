package main

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

func TestLive(t *testing.T) {
	api := newAPI(NewRoom())
	if err := api.Finalize(); err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(api)
	defer s.Close()
	defer api.StopStreams()

	res, err := http.Get(s.URL + "/messages")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	conn, _, err := websocket.Dial(t.Context(), s.URL+"/chat", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if err := conn.Write(t.Context(), websocket.MessageText, []byte(`{"text":" hi "}`)); err != nil {
		t.Fatal(err)
	}
	if _, b, err := conn.Read(t.Context()); err != nil || string(b) != `{"text":"hi"}` {
		t.Errorf("%s, %v", b, err)
	}
	events := bufio.NewReader(res.Body)
	for _, want := range []string{"id: 1\n", "data: {\"text\":\"hi\"}\n"} {
		if line, err := events.ReadString('\n'); line != want || err != nil {
			t.Errorf("%q, %v; want %q", line, err, want)
		}
	}
	page, err := http.Get(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	page.Body.Close()
	if page.StatusCode != 200 || !strings.HasPrefix(page.Header.Get("Content-Type"), "text/html") {
		t.Errorf("%d %v", page.StatusCode, page.Header)
	}
}
