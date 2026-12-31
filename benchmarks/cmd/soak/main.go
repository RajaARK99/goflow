// Command soak looks for problems that short tests do not show. It starts the
// server as another process, so it needs Linux:
//
//	soak -test mix -for 1h       # many kinds of requests; does memory grow?
//	soak -test live -conns 10000 # many open streams; does every event arrive?
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"github.com/golang-jwt/jwt/v5"
)

const (
	addr = "127.0.0.1:8099"
	base = "http://" + addr
)

func main() {
	test := flag.String("test", "mix", "mix, live, or server")
	duration := flag.Duration("for", time.Hour, "duration of mix")
	workers := flag.Int("workers", 16, "workers of mix")
	conns := flag.Int("conns", 10000, "connections of live")
	flag.Parse()
	if *test == "server" {
		if err := newServer().Run(addr); err != nil {
			log.Fatal(err)
		}
		return
	}

	self, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	if c, err := net.Dial("tcp", addr); err == nil {
		c.Close()
		log.Fatal("something else uses ", addr)
	}
	server := exec.Command(self, "-test", "server")
	server.Stderr = os.Stderr
	if err := server.Start(); err != nil {
		log.Fatal(err)
	}
	for i := 0; ; i++ {
		if c, err := net.Dial("tcp", addr); err == nil {
			c.Close()
			break
		} else if i == 100 {
			log.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	ok := false
	switch *test {
	case "mix":
		ok = mix(*duration, *workers)
	case "live":
		ok = live(*conns, server)
	}
	start := time.Now()
	if *test == "mix" { // live has already done it, and a second signal kills the server
		_ = server.Process.Signal(syscall.SIGTERM)
	}
	err = server.Wait()
	if *test == "mix" {
		fmt.Printf("server stopped after %v: %v\n", time.Since(start).Round(time.Millisecond), err)
	}
	if !ok || err != nil {
		fmt.Println("FAILED")
		os.Exit(1)
	}
	fmt.Println("PASSED")
}

func readStats() (s stats) {
	res, err := http.Get(base + "/stats")
	if err != nil {
		log.Print(err)
		return s
	}
	defer res.Body.Close()
	_ = json.NewDecoder(res.Body).Decode(&s)
	return s
}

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
	for i := range 25 {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"sku":"%s-%05d","count":%d}`, sku, i, i+1)
	}
	return b.String() + "]}"
}

var bigFile = bytes.Repeat([]byte("0123456789abcdef"), 2<<20/16)

func kinds() []*kind {
	json := []string{"Content-Type", "application/json", "Origin", "https://app.example.com"}
	return []*kind{
		{name: "order", share: 700, do: func(w *worker) error {
			id := w.rnd.IntN(1e8)
			start := time.Now()
			err := w.send("POST", "/orders", strings.NewReader(orderJSON(id, "SKU")), 200, fmt.Sprintf("user%d@", id), json...)
			w.mu.Lock()
			w.took = append(w.took, time.Since(start))
			w.mu.Unlock()
			return err
		}},
		{name: "invalid", share: 100, do: func(w *worker) error {
			return w.send("POST", "/orders", strings.NewReader(orderJSON(1, "SKU")[:700]), 400, "malformed_json", json...)
		}},
		{name: "refused", share: 50, do: func(w *worker) error {
			return w.send("POST", "/orders", strings.NewReader(`{"email":"x","pay":{"type":"zz"},"items":[]}`), 422, "invalid_union", json...)
		}},
		{name: "missing", share: 30, do: func(w *worker) error {
			return w.send("GET", fmt.Sprintf("/none/%d", w.rnd.Int()), nil, 404, "not_found")
		}},
		{name: "jwt", share: 50, do: func(w *worker) error {
			return w.send("GET", "/me", nil, 200, "user", "Authorization", "Bearer "+w.tokens[w.rnd.IntN(len(w.tokens))])
		}},
		{name: "limited", share: 40, do: func(w *worker) error {
			// So many addresses that nobody reaches the limit.
			ip := fmt.Sprintf("%d.%d.%d.%d", 1+w.rnd.IntN(99), w.rnd.IntN(256), w.rnd.IntN(256), w.rnd.IntN(256))
			return w.send("GET", "/limited", nil, 204, "", "X-Forwarded-For", ip)
		}},
		{name: "error", share: 5, do: func(w *worker) error { return w.send("GET", "/error", nil, 500, `"internal"`) }},
		{name: "panic", share: 5, do: func(w *worker) error { return w.send("GET", "/panic", nil, 500, `"internal"`) }},
		{name: "upload", share: 3, do: func(w *worker) error {
			const head = "--b\r\nContent-Disposition: form-data; name=\"title\"\r\n\r\nx\r\n--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"f\"\r\n\r\n"
			body := io.MultiReader(strings.NewReader(head), bytes.NewReader(bigFile), strings.NewReader("\r\n--b--\r\n"))
			return w.send("POST", "/files", body, 200, fmt.Sprint(len(bigFile)), "Content-Type", "multipart/form-data; boundary=b")
		}},
		{name: "cut-off", share: 5, do: func(w *worker) error { // a client that disappears in the middle
			c, err := net.Dial("tcp", addr)
			if err != nil {
				return err
			}
			defer c.Close()
			_, err = io.WriteString(c, "POST /files HTTP/1.1\r\nHost: x\r\nContent-Length: 9999999\r\nContent-Type: multipart/form-data; boundary=b\r\n\r\n--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"f\"\r\n\r\n"+string(bigFile[:1200<<10]))
			return err
		}},
		{name: "stream", share: 6, do: func(w *worker) error {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, "GET", base+"/live", nil)
			res, err := w.client.Do(req)
			if err != nil {
				return err
			}
			defer res.Body.Close()
			if err := w.send("POST", "/say", nil, 200, ""); err != nil {
				return err
			}
			line, err := bufio.NewReader(res.Body).ReadString('\n')
			if err == nil && !strings.HasPrefix(line, "id: ") {
				err = fmt.Errorf("event %q", line)
			}
			return err // leaves without a word
		}},
		{name: "websocket", share: 6, do: func(w *worker) error {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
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

func mix(duration time.Duration, workers int) bool {
	tokens := make([]string, 30000) // more than the server remembers
	for i := range tokens {
		tokens[i], _ = jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"iss": "soak", "aud": "soak", "sub": fmt.Sprintf("user%d", i), "exp": time.Now().Add(duration + time.Hour).Unix(),
		}).SignedString(secret)
	}
	all := kinds()
	total := 0
	for _, k := range all {
		total += k.share
	}
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: workers * 2}}
	var failures atomic.Int64
	done := make(chan struct{})
	var wg sync.WaitGroup
	var ws []*worker
	for i := range workers {
		w := &worker{client: client, rnd: rand.New(rand.NewPCG(uint64(i), 1)), tokens: tokens, mu: new(sync.Mutex)}
		ws = append(ws, w)
		wg.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				n := w.rnd.IntN(total)
				for _, k := range all {
					if n -= k.share; n < 0 {
						k.count.Add(1)
						if err := k.do(w); err != nil && failures.Add(1) <= 20 {
							log.Printf("%s: %v", k.name, err)
						}
						break
					}
				}
			}
		})
	}

	fmt.Printf("%6s %10s %8s %8s %8s | %8s %8s %9s %6s %6s %7s\n", "minute", "requests", "p50 us", "p99 us", "max ms", "heap KB", "objects", "memory KB", "gorout", "files", "uploads")
	start, every := time.Now(), min(time.Minute, duration/20)
	var heap []float64
	var last stats
	for time.Since(start) < duration {
		time.Sleep(every)
		var took []time.Duration
		for _, w := range ws {
			w.mu.Lock()
			took = append(took, w.took...)
			w.took = w.took[:0]
			w.mu.Unlock()
		}
		slices.Sort(took)
		n := int64(0)
		for _, k := range all {
			n += k.count.Load()
		}
		last = readStats()
		heap = append(heap, float64(last.HeapKB))
		if len(took) > 0 {
			fmt.Printf("%6.1f %10d %8d %8d %8d | %8d %8d %9d %6d %6d %7d\n", time.Since(start).Minutes(), n,
				took[len(took)/2].Microseconds(), took[len(took)*99/100].Microseconds(), took[len(took)-1].Milliseconds(),
				last.HeapKB, last.Objects, last.ResidentKB, last.Goroutines, last.Files, last.Uploads)
		}
	}
	close(done)
	wg.Wait()
	client.CloseIdleConnections()
	time.Sleep(3 * time.Second)
	idle := readStats()

	for _, k := range all {
		fmt.Printf("%-10s %d\n", k.name, k.count.Load())
	}
	// The first third is for filling caches; after that, memory must be flat.
	rest := heap[len(heap)/3:]
	half := len(rest) / 2
	a, b := median(rest[:half]), median(rest[half:])
	growth := (b - a) / a * 100
	fmt.Printf("failures: %d\nheap: %.0f KB, later %.0f KB (%+.1f%%)\nidle: %+v\n", failures.Load(), a, b, growth, idle)
	return failures.Load() == 0 && growth < 5 && idle.Goroutines < 20 && idle.Uploads == 0 && idle.Listeners == 0 && idle.Files < 20
}

func median(v []float64) float64 {
	v = slices.Clone(v)
	slices.Sort(v)
	if len(v) == 0 {
		return 0
	}
	return v[len(v)/2]
}

func live(conns int, server *exec.Cmd) bool {
	before := readStats()
	var open, received, ended, broken atomic.Int64
	var mu sync.Mutex
	var delays []time.Duration
	const rounds = 60
	start := time.Now()
	var wg sync.WaitGroup
	limit := make(chan struct{}, 200)
	for range conns {
		limit <- struct{}{}
		wg.Go(func() {
			c, err := net.Dial("tcp", addr)
			if err == nil {
				_, err = io.WriteString(c, "GET /live HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")
			}
			<-limit
			if err != nil {
				log.Print(err)
				broken.Add(1)
				return
			}
			defer c.Close()
			r := bufio.NewReaderSize(c, 512)
			res, err := http.ReadResponse(r, nil)
			if err != nil || res.StatusCode != 200 {
				broken.Add(1)
				return
			}
			open.Add(1)
			lines := bufio.NewReaderSize(res.Body, 256)
			next := 0
			var own []time.Duration
			for {
				line, err := lines.ReadString('\n')
				if err == io.EOF {
					ended.Add(1) // the server finished the response properly
					break
				}
				if err != nil {
					broken.Add(1)
					break
				}
				if data, ok := strings.CutPrefix(line, "data: "); ok {
					var t tick
					if json.Unmarshal([]byte(data), &t) != nil || next != 0 && t.N != next {
						broken.Add(1)
					}
					next = t.N + 1
					own = append(own, time.Since(time.UnixMicro(t.At)))
					received.Add(1)
				}
			}
			mu.Lock()
			delays = append(delays, own...)
			mu.Unlock()
		})
	}
	for int(open.Load()+broken.Load()) < conns && time.Since(start) < 2*time.Minute {
		time.Sleep(10 * time.Millisecond)
	}
	opened := time.Since(start)
	time.Sleep(time.Second)
	during := readStats()
	fmt.Printf("%d connections opened in %v, %d failed\n", open.Load(), opened.Round(time.Millisecond), broken.Load())
	fmt.Printf("server: %d KB of memory before, %d KB now: %.1f KB for each connection; %d goroutines\n",
		before.ResidentKB, during.ResidentKB, float64(during.ResidentKB-before.ResidentKB)/float64(conns), during.Goroutines)

	var busy []time.Duration
	for range rounds { // ordinary requests must stay fast meanwhile
		res, err := http.Post(base+"/say", "text/plain", nil)
		if err != nil {
			log.Print(err)
			return false
		}
		res.Body.Close()
		time.Sleep(200 * time.Millisecond)
		t := time.Now()
		if res, err := http.Post(base+"/orders", "application/json", strings.NewReader(orderJSON(1, "SKU"))); err == nil {
			io.Copy(io.Discard, res.Body)
			res.Body.Close()
			busy = append(busy, time.Since(t))
		}
		time.Sleep(800 * time.Millisecond)
	}
	want := open.Load() * rounds
	fmt.Printf("events: %d of %d arrived\n", received.Load(), want)
	slices.Sort(busy)
	fmt.Printf("an ordinary request meanwhile: median %v, slowest %v\n", busy[len(busy)/2].Round(time.Microsecond), busy[len(busy)-1].Round(time.Microsecond))

	start = time.Now()
	_ = server.Process.Signal(syscall.SIGTERM)
	wg.Wait()
	fmt.Printf("server asked to stop: all streams ended after %v, %d of them properly, %d broken\n", time.Since(start).Round(time.Millisecond), ended.Load(), broken.Load())
	slices.Sort(delays)
	if len(delays) == 0 {
		return false
	}
	at := func(p int) time.Duration { return delays[(len(delays)-1)*p/100].Round(100 * time.Microsecond) }
	fmt.Printf("time until an event arrives: median %v, 99%% %v, slowest %v\n", at(50), at(99), at(100))
	return broken.Load() == 0 && received.Load() == want && ended.Load() == open.Load()
}
