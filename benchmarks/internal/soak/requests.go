package soak

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// kind is a kind of request, with its share of all requests in per mille.
type kind struct {
	name  string
	share int
	do    func(*worker) error
	count atomic.Int64
}

type worker struct {
	client *http.Client
	rnd    *rand.Rand
	tokens []string
	took   []time.Duration // of orders, since the last report
	mu     *sync.Mutex
}

func (w *worker) send(method, path string, body io.Reader, want int, contains string, header ...string) error {
	req, err := http.NewRequest(method, base+path, body)
	if err != nil {
		return err
	}
	for i := 0; i < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := w.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode != want || !bytes.Contains(b, []byte(contains)) {
		return fmt.Errorf("%d %.200s, want %d %s", res.StatusCode, b, want, contains)
	}
	return nil
}

func orderJSON(id int, sku string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `{"email":"user%d@example.com","note":" hello ","pay":{"type":"card","number":"%08d"},"items":[`, id, id)
	for i := range itemsPerOrder {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"sku":"%s-%05d","count":%d}`, sku, i, i+1)
	}
	return b.String() + "]}"
}

const filePattern = "0123456789abcdef"

var bigFile = bytes.Repeat([]byte(filePattern), fileSize/len(filePattern))

func kinds() []*kind {
	json := []string{"Content-Type", "application/json", "Origin", "https://app.example.com"}
	return []*kind{
		{name: "order", share: shareOrder, do: func(w *worker) error {
			id := w.rnd.IntN(maxUserID)
			start := time.Now()
			err := w.send("POST", "/orders", strings.NewReader(orderJSON(id, "SKU")), http.StatusOK, fmt.Sprintf("user%d@", id), json...)
			w.mu.Lock()
			w.took = append(w.took, time.Since(start))
			w.mu.Unlock()
			return err
		}},
		{name: "invalid", share: shareInvalid, do: func(w *worker) error {
			return w.send("POST", "/orders", strings.NewReader(orderJSON(1, "SKU")[:brokenOrderSize]), http.StatusBadRequest, "malformed_json", json...)
		}},
		{name: "refused", share: shareRefused, do: func(w *worker) error {
			return w.send("POST", "/orders", strings.NewReader(`{"email":"x","pay":{"type":"zz"},"items":[]}`), http.StatusUnprocessableEntity, "invalid_union", json...)
		}},
		{name: "missing", share: shareMissing, do: func(w *worker) error {
			return w.send("GET", fmt.Sprintf("/none/%d", w.rnd.Int()), nil, http.StatusNotFound, "not_found")
		}},
		{name: "jwt", share: shareToken, do: func(w *worker) error {
			return w.send("GET", "/me", nil, http.StatusOK, "user", "Authorization", "Bearer "+w.tokens[w.rnd.IntN(len(w.tokens))])
		}},
		{name: "limited", share: shareLimited, do: func(w *worker) error {
			// So many addressesses that nobody reaches the limit.
			ip := fmt.Sprintf("%d.%d.%d.%d", 1+w.rnd.IntN(firstOctets), w.rnd.IntN(highestOctet), w.rnd.IntN(highestOctet), w.rnd.IntN(highestOctet))
			return w.send("GET", "/limited", nil, http.StatusNoContent, "", "X-Forwarded-For", ip)
		}},
		{name: "error", share: shareError, do: func(w *worker) error {
			return w.send("GET", "/error", nil, http.StatusInternalServerError, `"internal"`)
		}},
		{name: "panic", share: sharePanic, do: func(w *worker) error {
			return w.send("GET", "/panic", nil, http.StatusInternalServerError, `"internal"`)
		}},
		{name: "upload", share: shareUpload, do: func(w *worker) error {
			const head = "--b\r\nContent-Disposition: form-data; name=\"title\"\r\n\r\nx\r\n--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"f\"\r\n\r\n"
			body := io.MultiReader(strings.NewReader(head), bytes.NewReader(bigFile), strings.NewReader("\r\n--b--\r\n"))
			return w.send("POST", "/files", body, http.StatusOK, fmt.Sprint(len(bigFile)), "Content-Type", "multipart/form-data; boundary=b")
		}},
		{name: "cut-off", share: shareCutOff, do: func(w *worker) error { // a client that disappears in the middle
			c, err := net.Dial("tcp", address)
			if err != nil {
				return err
			}
			defer c.Close()
			_, err = io.WriteString(c, "POST /files HTTP/1.1\r\nHost: x\r\nContent-Length: 9999999\r\nContent-Type: multipart/form-data; boundary=b\r\n\r\n--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"f\"\r\n\r\n"+string(bigFile[:partialFile]))
			return err
		}},
		{name: "stream", share: shareStream, do: func(w *worker) error {
			ctx, cancel := context.WithTimeout(context.Background(), streamTimeout)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, "GET", base+"/live", nil)
			res, err := w.client.Do(req)
			if err != nil {
				return err
			}
			defer res.Body.Close()
			if err := w.send("POST", "/say", nil, http.StatusOK, ""); err != nil {
				return err
			}
			line, err := bufio.NewReader(res.Body).ReadString('\n')
			if err == nil && !strings.HasPrefix(line, "id: ") {
				err = fmt.Errorf("event %q", line)
			}
			return err // leaves without a word
		}},
		{name: "websocket", share: shareWebSocket, do: func(w *worker) error {
			ctx, cancel := context.WithTimeout(context.Background(), streamTimeout)
			defer cancel()
			c, _, err := websocket.Dial(ctx, base+"/echo", nil)
			if err != nil {
				return err
			}
			defer c.CloseNow()
			if err := c.Write(ctx, websocket.MessageText, []byte(`{"n":7,"at":1}`)); err != nil {
				return err
			}
			if _, b, err := c.Read(ctx); err != nil || string(b) != `{"n":7,"at":1}` {
				return fmt.Errorf("%s %v", b, err)
			}
			if w.rnd.IntN(2) == 0 {
				return c.Close(websocket.StatusNormalClosure, "")
			}
			return nil
		}},
	}
}
