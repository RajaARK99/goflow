package goflow

import (
	"cmp"
	"crypto/sha256"
	stdjson "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/RajaARK99/goflow/internal/ordered"
	"github.com/RajaARK99/goflow/z"
)

// openAPIVersions are the values of SpecVersion with the version that is
// written.
var openAPIVersions = map[string]string{"": "3.2.1", "3.2": "3.2.1", "3.1": "3.1.1"}

// OpenAPIConfig describes the generated OpenAPI document.
type OpenAPIConfig struct {
	// Path is the route that serves the document, such as "/openapi.json". If
	// it is empty, the document is only available from [Router.OpenAPI]. It
	// describes the whole API, so decide who may read it.
	Path string

	Title       string // required
	Version     string // of the API; required
	Description string
	Servers     []string // base URLs

	// SecuritySchemes are the ways to authenticate, by name. Those of an
	// [Authenticator] are added by themselves. The schemes given here are
	// only documentation.
	SecuritySchemes map[string]SecurityScheme
	// Security names the schemes of operations that do not declare their own.
	// Any one of them is enough.
	Security []string

	// SpecVersion is the version of the OpenAPI Specification: "3.2", which is
	// the default, or "3.1" for tools that do not support 3.2 yet. What only
	// 3.2 can express is left out then, and reported as a [Diagnostic].
	SpecVersion string

	// Strict turns everything that the document cannot express exactly into
	// an error of Finalize. Otherwise it is a [Diagnostic].
	Strict bool
}

// SecurityScheme documents a way to authenticate.
type SecurityScheme struct {
	Type         string      // "http", "apiKey", "oauth2", "openIdConnect", or "mutualTLS"
	Scheme       string      // for "http", such as "bearer"
	BearerFormat string      // for "http" with "bearer", such as "JWT"
	In           string      // for "apiKey": "header", "query", or "cookie"
	Name         string      // for "apiKey"
	OpenIDURL    string      // for "openIdConnect"
	Flows        *OAuthFlows // for "oauth2"
	Description  string
}

// OAuthFlows describes how clients get an OAuth 2.0 token. The implicit and
// password flows are left out, because OAuth 2.1 removes them.
type OAuthFlows struct {
	AuthorizationCode   *OAuthFlow
	ClientCredentials   *OAuthFlow
	DeviceAuthorization *OAuthFlow
}

// OAuthFlow describes one flow of [OAuthFlows].
type OAuthFlow struct {
	AuthorizationURL       string // for AuthorizationCode
	DeviceAuthorizationURL string // for DeviceAuthorization
	TokenURL               string
	RefreshURL             string            // optional
	Scopes                 map[string]string // descriptions by name
}

// WithOpenAPI generates an OpenAPI document from the routes, procedures, and
// schemas of the router.
func WithOpenAPI(cfg OpenAPIConfig) Option { return func(c *config) { c.openAPI = &cfg } }

// Hidden leaves a route out of the OpenAPI document.
func Hidden() RouteOption { return func(c *routeConfig) { c.hidden = true } }

// OpenAPI returns the generated document. It finalizes the router.
func (r *Router) OpenAPI() ([]byte, error) {
	if err := r.Finalize(); err != nil {
		return nil, err
	}
	if r.cfg.openAPI == nil {
		return nil, errors.New("goflow: OpenAPI is not configured; use WithOpenAPI")
	}
	return slices.Clone(r.table.Load().document.body), nil
}

// apiDocument is the finished document. The route that serves it is compiled
// before the document exists, so it refers to this.
type apiDocument struct {
	body []byte
	etag string
}

func (d *apiDocument) serve(c *Context) error {
	c.SetHeader("ETag", d.etag)
	c.SetHeader("Cache-Control", "no-cache") // reuse only after asking
	for _, tag := range strings.Split(strings.Join(c.req.Header.Values("If-None-Match"), ","), ",") {
		if tag = strings.TrimSpace(tag); tag == "*" || strings.TrimPrefix(tag, "W/") == d.etag {
			c.res.WriteHeader(http.StatusNotModified)
			return nil
		}
	}
	return c.Bytes(http.StatusOK, "application/json", d.body)
}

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

func (g *generator) securitySchemes() *ordered.Object {
	out := new(ordered.Object)
	for _, name := range slices.Sorted(maps.Keys(g.schemes)) {
		s := g.schemes[name]
		fail := func(format string, args ...any) {
			g.errs = append(g.errs, fmt.Errorf("OpenAPI security scheme %q: %w", name, fmt.Errorf(format, args...)))
		}
		o := object1("type", s.Type)
		switch s.Type {
		case "http":
			if s.Scheme == "" {
				fail("Scheme is required")
			}
			o.Set("scheme", s.Scheme)
			setText(o, "bearerFormat", s.BearerFormat)
		case "apiKey":
			if s.Name == "" || !slices.Contains([]string{"header", "query", "cookie"}, s.In) {
				fail(`Name is required, and In must be "header", "query", or "cookie"`)
			}
			o.Set("name", s.Name)
			o.Set("in", s.In)
		case "openIdConnect":
			if s.OpenIDURL == "" {
				fail("OpenIDURL is required")
			}
			o.Set("openIdConnectUrl", s.OpenIDURL)
		case "mutualTLS":
		case "oauth2":
			described := s.Flows
			if described != nil && described.DeviceAuthorization != nil && g.old {
				c := *described
				c.DeviceAuthorization = nil
				described = &c
				g.diagnostics = append(g.diagnostics, Diagnostic{Code: "needs_openapi_3_2", Route: "all",
					Message: fmt.Sprintf("the device authorization flow of %q is left out, because OpenAPI 3.1 does not have it", name)})
			}
			flows := oauthFlows(described, fail)
			if flows.Len() == 0 && s.Flows == described {
				fail("Flows is required")
			}
			o.Set("flows", flows)
		default:
			fail("unknown type %q", s.Type)
		}
		setText(o, "description", s.Description)
		out.Set(name, o)
	}
	return out
}

func oauthFlows(flows *OAuthFlows, fail func(string, ...any)) *ordered.Object {
	out := new(ordered.Object)
	if flows == nil {
		return out
	}
	for _, f := range []struct {
		name, urlName string
		flow          *OAuthFlow
		url           func(*OAuthFlow) string
	}{
		{"authorizationCode", "authorizationUrl", flows.AuthorizationCode, func(f *OAuthFlow) string { return f.AuthorizationURL }},
		{"clientCredentials", "", flows.ClientCredentials, nil},
		{"deviceAuthorization", "deviceAuthorizationUrl", flows.DeviceAuthorization, func(f *OAuthFlow) string { return f.DeviceAuthorizationURL }},
	} {
		if f.flow == nil {
			continue
		}
		o := new(ordered.Object)
		if f.url != nil {
			if f.url(f.flow) == "" {
				fail("the flow %s needs an %s", f.name, f.urlName)
			}
			o.Set(f.urlName, f.url(f.flow))
		}
		if f.flow.TokenURL == "" {
			fail("the flow %s needs a TokenURL", f.name)
		}
		o.Set("tokenUrl", f.flow.TokenURL)
		setText(o, "refreshUrl", f.flow.RefreshURL)
		scopes := new(ordered.Object)
		for _, name := range slices.Sorted(maps.Keys(f.flow.Scopes)) {
			scopes.Set(name, f.flow.Scopes[name])
		}
		o.Set("scopes", scopes)
		out.Set(f.name, o)
	}
	return out
}

// security returns requirements of which any one is enough.
func (g *generator) security(names []string) ([]any, error) {
	out := []any{}
	for _, name := range names {
		if _, ok := g.schemes[name]; !ok {
			return nil, fmt.Errorf("there is no security scheme %q", name)
		}
		out = append(out, object1(name, []string{}))
	}
	return out, nil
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

func (g *generator) pathParameters(op *operation) []any {
	var out []any
	for i, name := range op.params {
		out = append(out, g.parameter(op, inPath, name, i, z.FieldSchema{Schema: stdjson.RawMessage(`{"type":"string"}`), Required: true}))
	}
	return out
}

// parameter describes a value outside the body. index is that of the path
// parameter.
func (g *generator) parameter(op *operation, in, name string, index int, f z.FieldSchema) *ordered.Object {
	p := object1("name", name)
	p.Set("in", in)
	setText(p, "description", f.Description)
	if f.Required {
		p.Set("required", true)
	}
	if f.Deprecated {
		p.Set("deprecated", true)
	}
	p.Set("schema", f.Schema)
	if in == inPath && op.wildcard && index == len(op.params)-1 {
		p.Set("x-goflow-wildcard", true)
	}
	return p
}

// input documents parameters and the body. It returns the codes of the
// errors that reading them can cause, by status.
func (g *generator) input(op *operation, out *ordered.Object, id string) map[int][]string {
	codes := map[int][]string{}
	form := op.reg.proc.def.form
	body := func(schema any, required bool) {
		media := new(ordered.Object)
		if schema != nil {
			media.Set("schema", schema)
		}
		o := new(ordered.Object)
		if required {
			o.Set("required", true)
		}
		o.Set("content", object1(cmp.Or(form, "application/json"), media))
		out.Set("requestBody", o)
		if form == "" {
			codes[http.StatusBadRequest] = append(codes[http.StatusBadRequest], errMalformedJSON.Code, errBodyRequired.Code, errBodyRead.Code)
		} else {
			codes[http.StatusBadRequest] = append(codes[http.StatusBadRequest], errMalformed.Code)
			codes[http.StatusForbidden] = []string{errCrossOrigin.Code}
			encoding := new(ordered.Object)
			types := z.FileTypes(op.reg.proc.def.input.(*z.ObjectSchema))
			for _, name := range slices.Sorted(maps.Keys(types)) {
				if types[name] != "" {
					encoding.Set(name, object1("contentType", types[name]))
				}
			}
			if encoding.Len() > 0 {
				media.Set("encoding", encoding)
			}
		}
		codes[http.StatusRequestEntityTooLarge] = []string{errBodyTooLarge.Code}
		codes[http.StatusRequestTimeout] = []string{errBodyTimeout.Code}
		if form == formMultipart {
			codes[http.StatusRequestEntityTooLarge] = append(codes[http.StatusRequestEntityTooLarge], errFormTooLarge.Code)
		}
		codes[http.StatusUnsupportedMediaType] = []string{errMediaType.Code}
	}

	b := &op.reg.proc.def
	if b.extInput != nil {
		g.externalInput(op, out, codes, body, id)
		return codes
	}
	if b.input == nil {
		if p := g.pathParameters(op); len(p) > 0 {
			out.Set("parameters", p)
		}
		if !op.reg.proc.noInput {
			g.report(op, "missing_input_schema", "the body has no schema")
			body(nil, true)
			codes[http.StatusUnprocessableEntity] = []string{errValidation.Code}
		}
		return codes
	}

	codes[http.StatusUnprocessableEntity] = []string{errValidation.Code}
	plan, err := planInput(*b, op.reg.method, op.params)
	if err != nil {
		return codes // was reported when the route was compiled
	}
	if !plan.object {
		body(g.schemas.Convert(b.input), true)
		return codes
	}
	if plan.query {
		codes[http.StatusBadRequest] = append(codes[http.StatusBadRequest], errMalformedQuery.Code)
	}

	obj := b.input.(*z.ObjectSchema)
	inText := map[string]int{} // field => index in plan.fields
	for i, f := range plan.fields {
		if f.In != inForm {
			inText[f.Field] = i
		}
	}
	bodyFields := slices.DeleteFunc(obj.Fields(), func(name string) bool { _, ok := inText[name]; return ok })
	// The body comes first, so that its rules are reported with it. This also
	// reports rules about the object as a whole if there is no body.
	var bodySchema any
	if len(inText) == 0 {
		bodySchema = g.schemas.Convert(obj)
	} else {
		id := obj.ID()
		if id != "" {
			id += "Body"
		}
		bodySchema = g.schemas.ConvertFields(obj, bodyFields, id)
	}
	g.limits(op, nil)

	var params []any
	bodyRequired := false
	for _, f := range g.schemas.Fields(obj) {
		if i, ok := inText[f.Name]; ok {
			params = append(params, g.parameter(op, plan.fields[i].In, plan.fields[i].Key, plan.params[i], f))
		} else {
			bodyRequired = bodyRequired || f.Required
		}
	}
	g.limits(op, bodyFields)
	if len(params) > 0 {
		out.Set("parameters", params)
	}
	if plan.cookie {
		codes[http.StatusForbidden] = []string{errCrossOrigin.Code}
	}
	if plan.body || plan.form != "" {
		body(bodySchema, bodyRequired)
	}
	return codes
}

// limits reports what the last conversions could not express, except about
// the given fields.
func (g *generator) limits(op *operation, except []string) {
	for _, l := range g.schemas.Limitations() {
		if field, _, _ := strings.Cut(strings.ReplaceAll(l.Path, "[", "."), "."); slices.Contains(except, field) {
			continue
		}
		where := cmp.Or(l.Path, "the whole value")
		g.report(op, l.Code, "%s: %s", where, l.Message)
	}
}

func (g *generator) responses(op *operation, out *ordered.Object, codes map[int][]string, id string) {
	b := &op.reg.proc.def
	responses := new(ordered.Object)
	all := op.reg.proc.successes()
	for _, r := range slices.SortedFunc(slices.Values(all), func(a, b success) int { return a.status - b.status }) {
		suffix := "Output"
		if len(all) > 1 {
			suffix += strconv.Itoa(r.status)
		}
		responses.Set(strconv.Itoa(r.status), g.success(op, r, id+suffix))
	}

	messages := map[int][]string{}
	errs := slices.Clip(b.errs)
	for _, a := range op.reg.auth() {
		errs = append(errs, a.Errors...)
	}
	for _, e := range errs {
		if !slices.Contains(codes[e.Status], e.Code) {
			codes[e.Status] = append(codes[e.Status], e.Code)
			messages[e.Status] = append(messages[e.Status], e.Message)
		}
	}
	for _, status := range slices.Sorted(maps.Keys(codes)) {
		description := statusText(status)
		if m := messages[status]; len(m) > 0 {
			description = strings.Join(m, "; ")
		}
		schema := object1("$ref", schemaPrefix+"Problem")
		schema.Set("properties", object1("code", object1("enum", codes[status])))
		responses.Set(strconv.Itoa(status), problemResponse(description, schema))
	}
	responses.Set("default", problemResponse("Error", object1("$ref", schemaPrefix+"Problem")))
	out.Set("responses", responses)
}

func (g *generator) success(op *operation, r success, id string) *ordered.Object {
	out := object1("description", statusText(r.status))
	if r.empty {
		return out
	}
	if op.reg.proc.stream {
		out.Set("content", g.streamContent(op))
		return out
	}
	media := new(ordered.Object)
	switch {
	case r.def.extOutput != nil:
		media.Set("schema", g.externalSchema(op, r.def.extOutput, id))
	case r.def.output == nil:
		g.report(op, "missing_output_schema", "the response has no schema")
	case len(r.def.headers) == 0:
		media.Set("schema", g.schemas.Convert(r.def.output))
	default:
		obj := r.def.output.(*z.ObjectSchema)
		names := map[string]string{}
		for _, h := range r.def.headers {
			names[h.field] = h.key
		}
		headers := new(ordered.Object)
		for _, f := range g.schemas.Fields(obj) {
			if key, ok := names[f.Name]; ok {
				h := new(ordered.Object)
				setText(h, "description", f.Description)
				if f.Required {
					h.Set("required", true)
				}
				if f.Deprecated {
					h.Set("deprecated", true)
				}
				h.Set("schema", f.Schema)
				headers.Set(key, h)
			}
		}
		out.Set("headers", headers)
		rest := slices.DeleteFunc(obj.Fields(), func(name string) bool { return names[name] != "" })
		bodyID := obj.ID()
		if bodyID != "" {
			bodyID += "Body"
		}
		media.Set("schema", g.schemas.ConvertFields(obj, rest, bodyID))
	}
	out.Set("content", object1("application/json", media))
	return out
}

func statusText(status int) string {
	if s := http.StatusText(status); s != "" {
		return s
	}
	return "Status " + strconv.Itoa(status)
}

func problemResponse(description string, schema *ordered.Object) *ordered.Object {
	o := object1("description", description)
	o.Set("content", object1("application/problem+json", object1("schema", schema)))
	return o
}

const (
	problemSchema = `{"type":"object","description":"An error, as defined by RFC 9457.","properties":{` +
		`"title":{"type":"string"},"status":{"type":"integer"},"detail":{"type":"string"},` +
		`"code":{"type":"string","description":"Identifies the kind of error."},` +
		`"details":{"description":"Depends on the code."},` +
		`"errors":{"type":"array","description":"What is wrong with the input.","items":{"$ref":"` + schemaPrefix + `Issue"}}},` +
		`"required":["title","status","detail","code"]}`
	issueSchema = `{"type":"object","description":"One problem with the input. Further members depend on the code.","properties":{` +
		`"code":{"type":"string"},` +
		`"path":{"type":"array","description":"Field names and array indexes.","items":{"type":["string","integer"]}},` +
		`"message":{"type":"string"},` +
		`"in":{"type":"string","enum":["body","path","query","header","cookie","form"]}},` +
		`"required":["code","path","message"]}`
)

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
