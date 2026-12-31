package goflow

import (
	"crypto/sha256"
	stdjson "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/RajaARK99/goflow/internal/ordered"
	"github.com/RajaARK99/goflow/z"
)

// operation is a route as the generator needs it.
type operation struct {
	reg      *registration
	pattern  string
	params   []string
	wildcard bool // the last parameter is a wildcard
	label    string
}

func (o *operation) route() string { return o.reg.method + " " + o.pattern }

// template returns the OpenAPI form of the pattern.
func (o *operation) template() string {
	segs := strings.Split(o.pattern, "/")
	for i, s := range segs {
		if s != "" && (s[0] == ':' || s[0] == '*') {
			segs[i] = "{" + s[1:] + "}"
		} else {
			segs[i] = url.PathEscape(s)
		}
	}
	return strings.Join(segs, "/")
}

// generator builds the document.
type generator struct {
	cfg         *OpenAPIConfig
	schemas     *z.JSONSchemas
	errs        []error
	diagnostics []Diagnostic
	tags        []any
	seenTags    map[string]bool
	external    map[string]any // components made from external schemas
	schemes     map[string]SecurityScheme
	old         bool // OpenAPI 3.1
}

const schemaPrefix = "#/components/schemas/"

func object1(name string, value any) *ordered.Object {
	o := new(ordered.Object)
	o.Set(name, value)
	return o
}

func setText(o *ordered.Object, name, value string) {
	if value != "" {
		o.Set(name, value)
	}
}

// generate returns the document and what it cannot express.
func generate(cfg *OpenAPIConfig, ops []*operation) (*apiDocument, []Diagnostic, error) {
	g := &generator{cfg: cfg, schemas: z.NewJSONSchemas(schemaPrefix), seenTags: map[string]bool{}, external: map[string]any{}}
	g.authSchemes(ops)
	version, ok := openAPIVersions[cfg.SpecVersion]
	if !ok {
		g.errs = append(g.errs, fmt.Errorf("OpenAPI: SpecVersion must be \"3.2\" or \"3.1\", not %q", cfg.SpecVersion))
	}
	g.old = strings.HasPrefix(version, "3.1")
	schemes := g.securitySchemes()
	security, err := g.security(cfg.Security)
	if err != nil {
		g.errs = append(g.errs, fmt.Errorf("OpenAPI: %w", err))
	}
	paths := g.paths(ops)
	schemas := g.components()
	if cfg.Title == "" || cfg.Version == "" {
		g.errs = append(g.errs, errors.New("OpenAPI: Title and Version are required"))
	}
	if cfg.Strict {
		for _, d := range g.diagnostics {
			g.errs = append(g.errs, fmt.Errorf("OpenAPI (strict): %s: %s", d.Route, d.Message))
		}
	}
	if len(g.errs) > 0 {
		return nil, nil, errors.Join(g.errs...)
	}

	doc := object1("openapi", version)
	info := object1("title", cfg.Title)
	setText(info, "description", cfg.Description)
	info.Set("version", cfg.Version)
	doc.Set("info", info)
	if len(cfg.Servers) > 0 {
		var servers []any
		for _, s := range cfg.Servers {
			servers = append(servers, object1("url", s))
		}
		doc.Set("servers", servers)
	}
	doc.Set("paths", paths)
	components := object1("schemas", schemas)
	if schemes.Len() > 0 {
		components.Set("securitySchemes", schemes)
	}
	doc.Set("components", components)
	if len(cfg.Security) > 0 {
		doc.Set("security", security)
	}
	if len(g.tags) > 0 {
		doc.Set("tags", g.tags)
	}
	body, err := json.Marshal(doc, json.Deterministic(true))
	if err != nil {
		return nil, nil, fmt.Errorf("OpenAPI: %w", err)
	}
	return &apiDocument{body, fmt.Sprintf("%q", fmt.Sprintf("%x", sha256.Sum256(body))[:32])}, g.diagnostics, nil
}

func (g *generator) report(op *operation, code, format string, args ...any) {
	g.diagnostics = append(g.diagnostics, Diagnostic{Code: code, Route: op.route(), Message: fmt.Sprintf(format, args...)})
}

// methodOrder is the order of operations within a path.
var methodOrder = []string{"GET", "PUT", "POST", "DELETE", "OPTIONS", "HEAD", "PATCH", "QUERY"}

func (g *generator) paths(ops []*operation) *ordered.Object {
	rank := func(method string) int {
		if i := slices.Index(methodOrder, method); i >= 0 {
			return i
		}
		return len(methodOrder)
	}
	slices.SortStableFunc(ops, func(a, b *operation) int {
		if c := strings.Compare(a.pattern, b.pattern); c != 0 {
			return c
		}
		if c := rank(a.reg.method) - rank(b.reg.method); c != 0 {
			return c
		}
		return strings.Compare(a.reg.method, b.reg.method)
	})

	out := new(ordered.Object)
	templates := map[string]*operation{} // without names
	ids := map[string]*operation{}
	for _, op := range ops {
		if g.old && (rank(op.reg.method) >= len(methodOrder) || op.reg.method == "QUERY") {
			g.report(op, "needs_openapi_3_2", "the operation is left out, because OpenAPI 3.1 does not have the method %s", op.reg.method)
			continue
		}
		path := op.template()
		if first := templates[anonymous(path)]; first == nil {
			templates[anonymous(path)] = op
		} else if first.pattern != op.pattern {
			g.errs = append(g.errs, fmt.Errorf("%s: OpenAPI cannot tell %s from %s of %s; hide one of the routes", op.label, path, first.template(), first.label))
			continue
		}

		o, id := g.operation(op)
		if first := ids[id]; first != nil {
			g.errs = append(g.errs, fmt.Errorf("%s: the operation ID %q is also that of %s; set another with OperationID", op.label, id, first.label))
		}
		ids[id] = op

		item, _ := out.Get(path).(*ordered.Object)
		if item == nil {
			item = new(ordered.Object)
			out.Set(path, item)
		}
		if rank(op.reg.method) < len(methodOrder) {
			item.Set(strings.ToLower(op.reg.method), o)
			continue
		}
		extra, _ := item.Get("additionalOperations").(*ordered.Object)
		if extra == nil {
			extra = new(ordered.Object)
			item.Set("additionalOperations", extra)
		}
		extra.Set(op.reg.method, o)
	}
	return out
}

// anonymous removes the parameter names of a template.
func anonymous(template string) string {
	segs := strings.Split(template, "/")
	for i, s := range segs {
		if strings.HasPrefix(s, "{") {
			segs[i] = "{}"
		}
	}
	return strings.Join(segs, "/")
}

func (g *generator) operation(op *operation) (*ordered.Object, string) {
	fail := func(err error) { g.errs = append(g.errs, fmt.Errorf("%s: %w", op.label, err)) }
	if op.wildcard {
		g.report(op, "wildcard_path", "the parameter %q can contain slashes, which OpenAPI cannot express", op.params[len(op.params)-1])
	}
	out := new(ordered.Object)
	if op.reg.proc == nil {
		g.report(op, "missing_metadata", "a raw handler has no schemas to document; use a procedure or Hidden")
		id := operationID(op)
		out.Set("operationId", id)
		if p := g.pathParameters(op); len(p) > 0 {
			out.Set("parameters", p)
		}
		out.Set("responses", object1("default", object1("description", "Response")))
		if auth := op.reg.auth(); len(auth) > 0 {
			out.Set("security", authSecurity(auth))
		}
		return out, id
	}

	b := &op.reg.proc.def
	if len(b.tags) > 0 {
		out.Set("tags", b.tags)
		for _, t := range b.tags {
			if !g.seenTags[t] {
				g.seenTags[t] = true
				g.tags = append(g.tags, object1("name", t))
			}
		}
	}
	setText(out, "summary", b.summary)
	setText(out, "description", b.description)
	id := b.operationID
	if id == "" {
		id = operationID(op)
	}
	out.Set("operationId", id)

	codes := g.input(op, out, id)
	g.responses(op, out, codes, id)

	if b.deprecated {
		out.Set("deprecated", true)
	}
	if auth := op.reg.auth(); len(auth) > 0 {
		if b.security != nil {
			fail(errors.New("Security cannot be combined with Auth, which documents itself"))
		}
		out.Set("security", authSecurity(auth))
	} else if b.security != nil {
		s, err := g.security(b.security)
		if err != nil {
			fail(err)
		}
		out.Set("security", s)
	}
	g.limits(op, nil)
	return out, id
}

// operationID derives an ID such as "getUsersById".
func operationID(op *operation) string {
	var b strings.Builder
	b.WriteString(strings.ToLower(op.reg.method))
	title := func(s string) {
		for _, word := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			r := []rune(word)
			b.WriteRune(unicode.ToUpper(r[0]))
			b.WriteString(string(r[1:]))
		}
	}
	for s := range strings.SplitSeq(op.pattern, "/") {
		if s != "" && (s[0] == ':' || s[0] == '*') {
			b.WriteString("By")
		}
		title(s)
	}
	if op.pattern == "/" {
		b.WriteString("Root")
	}
	return b.String()
}

func (g *generator) components() *ordered.Object {
	all := map[string]any{"Problem": stdjson.RawMessage(problemSchema), "Issue": stdjson.RawMessage(issueSchema)}
	if err := g.schemas.Err(); err != nil {
		g.errs = append(g.errs, fmt.Errorf("OpenAPI: %w", err))
	}
	for _, d := range g.schemas.Definitions() {
		if _, reserved := all[d.ID]; reserved {
			g.errs = append(g.errs, fmt.Errorf("OpenAPI: the schema ID %q is reserved", d.ID))
		}
		all[d.ID] = d.Schema
	}
	for id, schema := range g.external {
		if _, taken := all[id]; taken {
			g.errs = append(g.errs, fmt.Errorf("OpenAPI: an external schema needs the ID %q, which is taken", id))
		}
		all[id] = schema
	}
	out := new(ordered.Object)
	for _, id := range slices.Sorted(maps.Keys(all)) {
		out.Set(id, all[id])
	}
	return out
}
