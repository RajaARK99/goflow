package route

import (
	"errors"
	"math/rand/v2"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func mustParse(t testing.TB, s string) Pattern {
	t.Helper()
	p, err := Parse(s)
	if err != nil {
		t.Fatalf("Parse(%q): %v", s, err)
	}
	return p
}

func build(t testing.TB, patterns ...string) *Tree[string] {
	t.Helper()
	tree := new(Tree[string])
	for _, s := range patterns {
		if _, err := tree.Insert(mustParse(t, s), &s); err != nil {
			t.Fatalf("Insert(%q): %v", s, err)
		}
	}
	return tree
}

func find(tree *Tree[string], path string) (string, []string) {
	v, spans := tree.Find(path, nil)
	if v == nil {
		return "", nil
	}
	var vals []string
	for _, s := range spans {
		vals = append(vals, path[s.Start:s.End])
	}
	return *v, vals
}

func TestParseRejectsInvalidPatterns(t *testing.T) {
	for _, s := range []string{
		"", "users", "//", "/a//b", "/a/./b", "/a/..", "/:", "/*", "/:1a", "/:a-b", "/:id.json",
		"/:a/:a", "/*rest/x", "/*rest/", "/a:b", "/a*b", "/a?b", "/a#b", "/{id}", "/a%20b", "/a b", "/a\nb",
	} {
		if _, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) succeeded, want error", s)
		}
	}
}

func TestParse(t *testing.T) {
	tests := []struct {
		in, shape string
		names     []string
	}{
		{"/", "/", nil},
		{"/users", "/users", nil},
		{"/users/", "/users/", nil},
		{"/users/:id", "/users/:", []string{"id"}},
		{"/u/:user_id/files/*path", "/u/:/files/*", []string{"user_id", "path"}},
		{"/café", "/café", nil},
	}
	for _, tt := range tests {
		p := mustParse(t, tt.in)
		if p.Shape() != tt.shape || !slices.Equal(p.Names, tt.names) {
			t.Errorf("Parse(%q) = shape %q names %q, want %q %q", tt.in, p.Shape(), p.Names, tt.shape, tt.names)
		}
	}
}

func TestRT2_SegmentKinds(t *testing.T) {
	tree := build(t, "/", "/a/b", "/p/:x", "/w/*rest", "/s/")
	tests := []struct {
		path, want string
		vals       []string
	}{
		{"/", "/", nil},
		{"/a/b", "/a/b", nil},
		{"/a", "", nil},
		{"/a/bc", "", nil},
		{"/p/1", "/p/:x", []string{"1"}},
		{"/p/", "", nil},
		{"/p/1/", "", nil},
		{"/p/1/2", "", nil},
		{"/w/1", "/w/*rest", []string{"1"}},
		{"/w/1/2/3", "/w/*rest", []string{"1/2/3"}},
		{"/w/", "", nil},
		{"/w", "", nil},
		{"/s/", "/s/", nil},
		{"/s", "", nil},
		{"", "", nil},
	}
	for _, tt := range tests {
		got, vals := find(tree, tt.path)
		if got != tt.want || !slices.Equal(vals, tt.vals) {
			t.Errorf("Find(%q) = %q %q, want %q %q", tt.path, got, vals, tt.want, tt.vals)
		}
	}
}

func TestRT4_Backtracking(t *testing.T) {
	tree := build(t, "/a/b/c", "/a/:x/d", "/a/*all", "/a/bee")
	for path, want := range map[string]string{
		"/a/b/c": "/a/b/c", "/a/b/d": "/a/:x/d", "/a/b/e": "/a/*all", "/a/be": "/a/*all", "/a/bee": "/a/bee",
	} {
		if got, _ := find(tree, path); got != want {
			t.Errorf("Find(%q) = %q, want %q", path, got, want)
		}
	}
	if _, vals := find(tree, "/a/b/e"); !slices.Equal(vals, []string{"b/e"}) {
		t.Errorf("values left over from a failed branch: %q", vals)
	}
}

func TestInsertReportsDuplicateShape(t *testing.T) {
	tree := build(t, "/u/:id")
	v := "/u/:name"
	prev, err := tree.Insert(mustParse(t, v), &v)
	if !errors.Is(err, ErrDuplicate) || prev == nil || *prev != "/u/:id" {
		t.Fatalf("Insert = %v, %v; want the existing route and ErrDuplicate", prev, err)
	}
}

// matchAll sends a request path to the pattern "/*all" and returns the decoded
// value.
func matchAll(t testing.TB, tree *Tree[string], raw string) (string, bool) {
	t.Helper()
	u, err := url.ParseRequestURI(raw)
	if err != nil {
		t.Fatal(err)
	}
	path, escaped, ok := Normalize(u)
	if !ok {
		return "", false
	}
	found, vals := find(tree, path)
	if found == "" {
		return "", false
	}
	if escaped {
		return Unescape(vals[0]), true
	}
	return vals[0], true
}

func TestSpellings(t *testing.T) {
	tree := build(t, "/*all")
	for raw, want := range map[string]string{
		"/users/1": "users/1", "/%75sers/1": "users/1", "/u/a%2Fb": "u/a/b", "/u/a%2fb": "u/a/b", "/u/100%25": "u/100%", "/u/%2570": "u/%70",
		"/u/100%25/a%2Fb": "u/100%/a/b", "/caf%C3%A9": "café", "/a.b/.hidden/..x": "a.b/.hidden/..x", "/a/": "a/", "/...": "...", "/a//": "", "/a/..x/": "a/..x/",
		"/": "", "//a": "", "/a//b": "", "/%61//b": "", "/a/./b": "", "/a/..": "", "/a/../": "", "/%2e%2e/b": "", "/f/..%2F..%2Fetc": "", "/f/a%2F..": "", "/.": "",
	} {
		if got, ok := matchAll(t, tree, raw); got != want || ok != (want != "") {
			t.Errorf("%s: %q, %v; want %q", raw, got, ok, want)
		}
	}
	params := build(t, "/p/:x/y", "/p/:x")
	for path, want := range map[string]string{"/p/a": "/p/:x", "/p/..": "", "/p/.": "", "/p/../y": "", "/p/...": "/p/:x", "/p//y": ""} {
		if got, _ := find(params, path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
	if _, _, ok := Normalize(&url.URL{Path: ""}); ok {
		t.Error("empty path accepted")
	}
}

func TestUnescapeDecodesOnce(t *testing.T) {
	for in, want := range map[string]string{"a": "a", "a%2Fb": "a/b", "100%25": "100%", "%2570": "%70"} {
		if got := Unescape(in); got != want {
			t.Errorf("Unescape(%q) = %q, want %q", in, got, want)
		}
	}
}

// reference is a deliberately naive matcher: compare every pattern and keep
// the best one, segment by segment from the left.
func reference(t testing.TB, patterns []string, path string) (best string, bestVals []string) {
	rank := func(s string) int {
		switch {
		case strings.HasPrefix(s, ":"):
			return 1
		case strings.HasPrefix(s, "*"):
			return 2
		}
		return 0
	}
	var bestRank []int
	segs := strings.Split(path, "/")[1:]
next:
	for _, p := range patterns {
		var ranks []int
		var vals []string
		ps := strings.Split(p, "/")[1:]
		for i, s := range ps {
			if i >= len(segs) {
				continue next
			}
			r := rank(s)
			ranks = append(ranks, r)
			switch r {
			case 0:
				if s != segs[i] {
					continue next
				}
			case 1:
				if segs[i] == "" {
					continue next
				}
				vals = append(vals, segs[i])
			case 2:
				rest := strings.Join(segs[i:], "/")
				if rest == "" {
					continue next
				}
				vals = append(vals, rest)
			}
		}
		if rank(ps[len(ps)-1]) != 2 && len(ps) != len(segs) {
			continue
		}
		if bestRank == nil || slices.Compare(ranks, bestRank) < 0 {
			best, bestVals, bestRank = p, vals, ranks
		}
	}
	return best, bestVals
}

func randomCase(r *rand.Rand) (patterns []string, paths []string) {
	lits := []string{"a", "ab", "abc", "b", "ba", "é"}
	seen := map[string]bool{}
	for range 1 + r.IntN(12) {
		var b, shape strings.Builder
		n := 1 + r.IntN(4)
		for i := range n {
			b.WriteByte('/')
			shape.WriteByte('/')
			switch k := r.IntN(6); {
			case k == 0 && i == n-1:
				b.WriteString("*w")
				shape.WriteByte('*')
			case k <= 2:
				b.WriteString(":p" + string(rune('0'+i)))
				shape.WriteByte(':')
			default:
				l := lits[r.IntN(len(lits))]
				b.WriteString(l)
				shape.WriteString(l)
			}
		}
		if !seen[shape.String()] {
			seen[shape.String()] = true
			patterns = append(patterns, b.String())
		}
	}
	for range 30 {
		var b strings.Builder
		for range 1 + r.IntN(5) {
			b.WriteString("/" + lits[r.IntN(len(lits))])
		}
		if r.IntN(8) == 0 {
			b.WriteByte('/')
		}
		paths = append(paths, b.String())
	}
	return patterns, paths
}

func checkAgainstReference(t testing.TB, seed uint64) {
	r := rand.New(rand.NewPCG(seed, 1))
	patterns, paths := randomCase(r)
	for range 3 {
		r.Shuffle(len(patterns), func(i, j int) { patterns[i], patterns[j] = patterns[j], patterns[i] })
		tree := build(t, patterns...)
		for _, path := range paths {
			got, vals := find(tree, path)
			want, wantVals := reference(t, patterns, path)
			if got != want || !slices.Equal(vals, wantVals) {
				t.Fatalf("seed %d: Find(%q) = %q %q, reference %q %q\npatterns %q", seed, path, got, vals, want, wantVals, patterns)
			}
		}
	}
}

func TestRT3_AgreesWithReferenceInAnyOrder(t *testing.T) {
	for seed := range uint64(3000) {
		checkAgainstReference(t, seed)
	}
}

func FuzzTreeAgainstReference(f *testing.F) {
	f.Add(uint64(1))
	f.Fuzz(func(t *testing.T, seed uint64) { checkAgainstReference(t, seed) })
}

func FuzzNormalize(f *testing.F) {
	tree := build(f, "/*all")
	for _, s := range []string{"/a", "/a%2Fb", "/%2e%2e/x", "//", "/a%252e"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		u, err := url.ParseRequestURI(raw)
		if err != nil || !strings.HasPrefix(u.Path, "/") {
			return
		}
		got, ok := matchAll(t, tree, raw)
		// The rules, written down as simply as possible.
		want := len(u.Path) > 1
		segs := strings.Split(u.EscapedPath()[1:], "/")
		for i, s := range segs {
			want = want && (s != "" || i == len(segs)-1)
		}
		for s := range strings.SplitSeq(u.Path, "/") {
			want = want && s != "." && s != ".."
		}
		if ok != want || ok && got != u.Path[1:] {
			t.Fatalf("%q: %q, %v; want %q, %v", raw, got, ok, u.Path[1:], want)
		}
	})
}

func TestFindDoesNotAllocate(t *testing.T) {
	tree := build(t, "/users/:id/posts/:post", "/users/me")
	buf := make([]Span, 0, 8)
	if n := testing.AllocsPerRun(100, func() { tree.Find("/users/1/posts/2", buf) }); n != 0 {
		t.Errorf("Find allocates %v times", n)
	}
}
