package benchmarks

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/RajaARK99/goflow/benchmarks/internal/payload"
)

// The comparison is only fair if everybody gives the same answers.
func TestContestantsAgree(t *testing.T) {
	good := payload.JSON(payload.New(1 << 10))
	bad := bytes.Replace(good, []byte(`"count":1,`), []byte(`"count":0,`), 1)
	extra := append([]byte(`{"zz":1,`), good[1:]...)
	send := map[string]func(*http.Request) (int, []byte){}
	for name, h := range map[string]http.Handler{"goflow": Goflow(), "nethttp": NetHTTP(), "bunrouter": Bunrouter(), "chi": Chi(), "echo": Echo(), "goflow-input": GoflowInput()} {
		send[name] = func(r *http.Request) (int, []byte) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w.Code, w.Body.Bytes()
		}
	}
	for name, immutable := range map[string]bool{"fiber": false, "fiber-immutable": true} {
		app := Fiber(immutable)
		send[name] = func(r *http.Request) (int, []byte) {
			resp, err := app.Test(r)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(resp.Body)
			return resp.StatusCode, b
		}
	}
	for name, f := range send {
		request := func(body []byte) *http.Request {
			r := httptest.NewRequest("POST", "/orders", bytes.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			return r
		}
		if code, b := f(request(good)); code != 200 || !bytes.Equal(b, good) {
			t.Errorf("%s: %d %.80s", name, code, b)
		}
		for _, body := range [][]byte{bad, extra} {
			if code, _ := f(request(body)); code != 422 {
				t.Errorf("%s accepted invalid input: %d", name, code)
			}
		}
	}
}
