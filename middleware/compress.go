package middleware

import (
	"compress/gzip"
	"io"
	"mime"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/RajaARK99/goflow"
)

// minCompressed is the size from which compression is worth its time.
const minCompressed = 1 << 10

// Compress sends text formats such as JSON with gzip, if the client accepts it
// and the response has at least 1 KB. Event streams are left alone.
//
// Do not compress a response that has both a secret and text that somebody
// else can choose, because its size would tell something about the secret. A
// handler prevents it with the header "Cache-Control: no-transform".
func Compress() goflow.Middleware {
	// A compressor needs about 1 MB, so their number is limited. Responses
	// beyond it are sent as they are.
	slots := make(chan struct{}, 2*runtime.GOMAXPROCS(0))
	return goflow.WrapHTTP(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			addVary(w.Header(), "Accept-Encoding")
			if r.Method == http.MethodHead || !acceptsGzip(r.Header.Values("Accept-Encoding")) {
				next.ServeHTTP(w, r)
				return
			}
			g := &gzipWriter{ResponseWriter: w, slots: slots}
			defer g.giveBack()
			next.ServeHTTP(g, r)
			g.finish()
		})
	})
}

func addVary(h http.Header, name string) {
	for _, v := range h.Values("Vary") {
		for part := range strings.SplitSeq(v, ",") {
			if part = strings.TrimSpace(part); part == "*" || strings.EqualFold(part, name) {
				return
			}
		}
	}
	h.Add("Vary", name)
}

func acceptsGzip(header []string) bool {
	found, any := -1.0, -1.0
	for _, h := range header {
		for part := range strings.SplitSeq(h, ",") {
			coding, params, _ := strings.Cut(part, ";")
			q := 1.0
			if v, ok := strings.CutPrefix(strings.ReplaceAll(params, " ", ""), "q="); ok {
				var err error
				if q, err = strconv.ParseFloat(v, 64); err != nil {
					q = 0
				}
			}
			switch coding = strings.TrimSpace(coding); {
			case strings.EqualFold(coding, "gzip"), strings.EqualFold(coding, "x-gzip"):
				found = max(found, q)
			case coding == "*":
				any = q
			}
		}
	}
	return found > 0 || found < 0 && any > 0
}

var compressors = sync.Pool{New: func() any {
	// Higher levels take up to twice the time and save little on JSON.
	w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
	return w
}}

// gzipWriter holds back the header and the first bytes until it is clear
// whether the response is worth compressing.
type gzipWriter struct {
	http.ResponseWriter
	slots  chan struct{}
	status int
	held   []byte
	gz     *gzip.Writer
	plain  bool // decided against compression
}

func (g *gzipWriter) decided() bool { return g.gz != nil || g.plain }

func (g *gzipWriter) WriteHeader(status int) {
	if g.status != 0 || status < 200 && status != http.StatusSwitchingProtocols {
		g.ResponseWriter.WriteHeader(status) // informational, or a mistake for net/http to report
		return
	}
	g.status = status
	size, err := strconv.Atoi(g.Header().Get("Content-Length"))
	if known := err == nil; known && size < minCompressed || !g.suitable() {
		g.sendPlain()
	}
}

// suitable reports whether the kind of response can be compressed.
func (g *gzipWriter) suitable() bool {
	h := g.Header()
	switch {
	case g.status < 200, g.status == http.StatusNoContent, g.status == http.StatusNotModified, g.status == http.StatusPartialContent:
		return false
	case h.Get("Content-Encoding") != "", h.Get("Content-Range") != "":
		return false
	case strings.Contains(strings.ToLower(h.Get("Cache-Control")), "no-transform"):
		return false
	}
	ct := h.Get("Content-Type")
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return ct == "" // is detected from the first bytes
	}
	switch mt {
	case "text/event-stream", "application/jsonl":
		return false
	case "application/json", "application/javascript", "application/xml", "application/yaml", "image/svg+xml", "application/wasm":
		return true
	}
	return strings.HasPrefix(mt, "text/") || strings.HasSuffix(mt, "+json") || strings.HasSuffix(mt, "+xml")
}

func (g *gzipWriter) Write(b []byte) (int, error) {
	if g.status == 0 {
		g.WriteHeader(http.StatusOK)
	}
	if !g.decided() {
		if len(g.held)+len(b) < minCompressed {
			g.held = append(g.held, b...)
			return len(b), nil
		}
		if err := g.start(b); err != nil {
			return 0, err
		}
	}
	if g.gz != nil {
		return g.gz.Write(b)
	}
	return g.ResponseWriter.Write(b)
}

// start begins a response of which next is about to be written.
func (g *gzipWriter) start(next []byte) error {
	h := g.Header()
	if h.Get("Content-Type") == "" {
		h.Set("Content-Type", http.DetectContentType(append(g.held, next...)))
	}
	if !g.suitable() {
		return g.sendPlain()
	}
	select {
	case g.slots <- struct{}{}:
	default:
		return g.sendPlain()
	}
	h.Del("Content-Length")
	h.Del("Accept-Ranges")
	h.Set("Content-Encoding", "gzip")
	if tag := h.Get("ETag"); strings.HasPrefix(tag, `"`) {
		h.Set("ETag", "W/"+tag) // the bytes differ from those it was made for
	}
	g.ResponseWriter.WriteHeader(g.status)
	g.gz = compressors.Get().(*gzip.Writer)
	g.gz.Reset(g.ResponseWriter)
	_, err := g.gz.Write(g.held)
	return err
}

func (g *gzipWriter) sendPlain() error {
	g.plain = true
	g.ResponseWriter.WriteHeader(g.status)
	if len(g.held) == 0 {
		return nil
	}
	_, err := g.ResponseWriter.Write(g.held)
	return err
}

// FlushError is found by [http.ResponseController].
func (g *gzipWriter) FlushError() error {
	if g.status == 0 {
		g.WriteHeader(http.StatusOK)
	}
	if !g.decided() {
		if err := g.start(nil); err != nil {
			return err
		}
	}
	if g.gz != nil {
		if err := g.gz.Flush(); err != nil {
			return err
		}
	}
	return http.NewResponseController(g.ResponseWriter).Flush()
}

// Unwrap lets [http.ResponseController] reach the original writer.
func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

// finish completes a response after the handler has returned.
func (g *gzipWriter) finish() {
	if g.status != 0 && !g.decided() {
		_ = g.sendPlain() // it stayed small
	}
	if g.gz != nil {
		_ = g.gz.Close() // fails only if the client has gone
	}
}

// giveBack also runs after a panic. The response is then incomplete, and the
// missing end of the gzip data tells the client.
func (g *gzipWriter) giveBack() {
	if g.gz == nil {
		return
	}
	g.gz.Reset(io.Discard) // do not keep the response alive
	compressors.Put(g.gz)
	<-g.slots
	g.gz = nil
}
