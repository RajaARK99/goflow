package z

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/RajaARK99/goflow/internal/ordered"
	"github.com/RajaARK99/goflow/internal/regexsyntax"
)

// ToJSONSchema converts a schema to JSON Schema draft 2020-12, like
// z.toJSONSchema. Rules that JSON Schema cannot express become members that
// start with "x-goflow-"; use [JSONSchemas] to list them.
func ToJSONSchema(s Schema) (stdjson.RawMessage, error) {
	if _, err := Compile[any](s, func(c *compileConfig) { c.documentOnly = true }); err != nil {
		return nil, err
	}
	c := NewJSONSchemas("#/$defs/")
	root := c.convert(s.schema(), "")
	out := new(ordered.Object)
	out.Set("$schema", "https://json-schema.org/draft/2020-12/schema")
	out.Append(root)
	if defs := c.Definitions(); len(defs) > 0 {
		d := new(ordered.Object)
		for _, def := range defs {
			d.Set(def.ID, def.Schema)
		}
		out.Set("$defs", d)
	}
	if err := c.Err(); err != nil {
		return nil, err
	}
	return encode(out), nil
}

// JSONSchemas converts several schemas and collects the ones that have an ID,
// which are then referred to instead of repeated. It must not be used
// concurrently. The schemas must be valid, as reported by [Compile].
type JSONSchemas struct {
	prefix      string
	defs        map[string]*definition
	inline      []*node // being converted without an ID
	limitations []Limitation
	errs        []error
}

type definition struct {
	rules []byte // without documentation
	meta  Meta
	busy  bool // being converted or compared
	// checked has the nodes that are known to have the same rules.
	checked []*node
	// later has nodes with this ID that were found while it was busy.
	later []*node
	out   *ordered.Object
}

// Limitation is a rule that JSON Schema cannot express.
type Limitation struct {
	Code    string // such as "unrepresentable_refinement"
	Path    string // the field, such as "users[].name", or "" for the whole
	Message string
}

// Definition is a schema with an ID.
type Definition struct {
	ID     string
	Schema stdjson.RawMessage
}

// FieldSchema is the documentation of one object field.
type FieldSchema struct {
	Name        string
	Schema      stdjson.RawMessage
	Required    bool
	Description string
	Deprecated  bool
}

// NewJSONSchemas returns an empty collection. refPrefix comes before the ID
// in references, such as "#/$defs/".
func NewJSONSchemas(refPrefix string) *JSONSchemas {
	return &JSONSchemas{prefix: refPrefix, defs: map[string]*definition{}}
}

// Convert converts a schema.
func (c *JSONSchemas) Convert(s Schema) stdjson.RawMessage {
	return encode(c.convert(nodeOf(s), ""))
}

// Fields converts the fields of an object one by one.
func (c *JSONSchemas) Fields(o *ObjectSchema) []FieldSchema {
	out := make([]FieldSchema, len(o.n.fields))
	for i, f := range o.n.fields {
		meta := f.node.meta
		out[i] = FieldSchema{
			Name: f.name, Schema: encode(c.convert(f.node, f.name)), Required: isRequired(f.node),
			Description: meta.Description, Deprecated: meta.Deprecated,
		}
	}
	return out
}

// ConvertFields converts an object as if it had only the named fields. A
// non-empty id makes the result a definition.
func (c *JSONSchemas) ConvertFields(o *ObjectSchema, names []string, id string) stdjson.RawMessage {
	n := *o.n
	n.fields = slices.DeleteFunc(slices.Clone(n.fields), func(f FieldDef) bool { return !slices.Contains(names, f.name) })
	n.meta.ID = id
	return encode(c.convert(&n, ""))
}

// Definitions returns the converted schemas with an ID, ordered by ID.
func (c *JSONSchemas) Definitions() []Definition {
	var out []Definition
	for id, d := range c.defs {
		if d.out != nil {
			out = append(out, Definition{id, encode(d.out)})
		}
	}
	slices.SortFunc(out, func(a, b Definition) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// Limitations returns what was found since the last call.
func (c *JSONSchemas) Limitations() []Limitation {
	out := c.limitations
	c.limitations = nil
	return out
}

// Err reports two different schemas with one ID, invalid IDs, and recursion
// without an ID.
func (c *JSONSchemas) Err() error { return errors.Join(c.errs...) }

func encode(v any) []byte {
	var buf bytes.Buffer
	if err := json.MarshalWrite(&buf, v, json.Deterministic(true)); err != nil {
		// Only examples given by the application can fail to encode.
		return []byte(`{}`)
	}
	return buf.Bytes()
}

func (c *JSONSchemas) limit(code, path, format string, args ...any) {
	l := Limitation{code, path, fmt.Sprintf(format, args...)}
	if !slices.Contains(c.limitations, l) {
		c.limitations = append(c.limitations, l)
	}
}

func isRequired(n *node) bool {
	for n.kind == kindLazy && !n.optional {
		n = nodeOf(n.lazy())
	}
	return !n.optional && n.fallback == nil
}

var validID = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// convert returns the schema of n where it is used.
func (c *JSONSchemas) convert(n *node, path string) *ordered.Object {
	optionalUse := n
	for n.kind == kindLazy {
		n = nodeOf(n.lazy())
	}
	nullable := optionalUse.nullable || n.nullable

	var out *ordered.Object
	if n.meta.ID != "" {
		out = c.reference(n, path)
		if nullable {
			out = object("anyOf", []any{out, object("type", "null")})
		}
	} else {
		if slices.Contains(c.inline, n) {
			c.errs = append(c.errs, fmt.Errorf("%s: a recursive schema needs an ID, set with Meta", orRoot(path)))
			return new(ordered.Object)
		}
		c.inline = append(c.inline, n)
		out = c.documented(n, path, nullable)
		c.inline = c.inline[:len(c.inline)-1]
	}
	if n.fallback != nil {
		out.Set("default", stdjson.RawMessage(n.fallback))
	}
	return out
}

func orRoot(path string) string {
	if path == "" {
		return "schema"
	}
	return path
}

func object(name string, value any) *ordered.Object {
	o := new(ordered.Object)
	o.Set(name, value)
	return o
}

// reference returns a reference to n, which it converts on first use. If the
// documentation differs from that of the definition, it is given beside the
// reference.
func (c *JSONSchemas) reference(n *node, path string) *ordered.Object {
	id := n.meta.ID
	ref := object("$ref", c.prefix+id)
	d := c.defs[id]
	if d == nil {
		if !validID.MatchString(id) {
			c.errs = append(c.errs, fmt.Errorf("%s: the ID %q may contain only letters, digits, and . _ -", orRoot(path), id))
		}
		d = &definition{meta: n.meta, busy: true, checked: []*node{n}}
		c.defs[id] = d
		// Recursion through a definition is fine, also if the conversion
		// started with a schema inside it.
		inline := c.inline
		c.inline = nil
		d.out = c.documented(n, id, false)
		c.inline = inline
		d.rules = c.compare(n)
		for _, other := range d.later { // may grow, but one round is enough
			c.check(d, other, path)
		}
		d.busy, d.later = false, nil
		return ref
	}
	if d.busy {
		d.later = append(d.later, n)
	} else {
		d.busy = true
		c.check(d, n, path)
		d.busy, d.later = false, nil
	}
	if n.meta.Title != d.meta.Title {
		ref.Set("title", n.meta.Title)
	}
	if n.meta.Description != d.meta.Description {
		ref.Set("description", n.meta.Description)
	}
	return ref
}

// check reports a node that has the ID of d but different rules.
func (c *JSONSchemas) check(d *definition, n *node, path string) {
	if slices.Contains(d.checked, n) {
		return
	}
	d.checked = append(d.checked, n)
	if !bytes.Equal(d.rules, c.compare(n)) {
		c.errs = append(c.errs, fmt.Errorf("%s: two different schemas have the ID %q", orRoot(path), n.meta.ID))
	}
}

// compare returns the rules of n in a form that can be compared. Their
// limitations were reported with the definition.
func (c *JSONSchemas) compare(n *node) []byte {
	reported, inline := c.limitations, c.inline
	c.inline = nil
	rules := encode(c.rules(n, n.meta.ID, false))
	c.limitations, c.inline = reported, inline
	return rules
}

// documented returns the rules of n with its documentation.
func (c *JSONSchemas) documented(n *node, path string, nullable bool) *ordered.Object {
	out := new(ordered.Object)
	if n.meta.Title != "" {
		out.Set("title", n.meta.Title)
	}
	if n.meta.Description != "" {
		out.Set("description", n.meta.Description)
	}
	out.Append(c.rules(n, path, nullable))
	if len(n.meta.Examples) > 0 {
		out.Set("examples", n.meta.Examples)
	}
	if n.meta.Deprecated {
		out.Set("deprecated", true)
	}
	return out
}

// rules returns what n accepts. path is where limitations are reported.
func (c *JSONSchemas) rules(n *node, path string, nullable bool) *ordered.Object {
	out := new(ordered.Object)
	typ := func(name string) {
		if nullable {
			out.Set("type", []string{name, "null"})
		} else {
			out.Set("type", name)
		}
	}
	switch n.kind {
	case kindString:
		typ("string")
		c.stringRules(out, n, path)
	case kindBool:
		typ("boolean")
	case kindInt:
		typ("integer")
		c.intRules(out, n)
	case kindNumber:
		typ("number")
		out.Set("format", "double")
		c.numberRules(out, n)
	case kindEnum:
		typ(valueType(n.values[0]))
		switch {
		case nullable:
			out.Set("enum", append(slices.Clone(n.values), nil))
		case len(n.values) == 1:
			out.Set("const", n.values[0])
		default:
			out.Set("enum", n.values)
		}
	case kindArray:
		typ("array")
		out.Set("items", c.convert(n.item, path+"[]"))
		setLengths(out, n, "minItems", "maxItems")
	case kindFile:
		typ("string")
		out.Set("format", "binary")
		types, minSize, maxSize := fileRules(n)
		if len(types) == 1 && !strings.Contains(types[0], "*") {
			out.Set("contentMediaType", types[0])
		}
		// Not minLength and maxLength, which count characters.
		if minSize > 0 {
			out.Set("x-goflow-minSize", minSize)
		}
		if maxSize >= 0 {
			out.Set("x-goflow-maxSize", maxSize)
		}
	case kindTuple:
		typ("array")
		items := make([]any, len(n.items))
		for i, item := range n.items {
			items[i] = c.convert(item, fmt.Sprintf("%s[%d]", path, i))
		}
		out.Set("prefixItems", items)
		out.Set("items", false)
		out.Set("minItems", len(items))
		out.Set("maxItems", len(items))
	case kindUnion:
		c.union(out, n, path, nullable)
	case kindTransform:
		c.limit("transform", path, "a function converts the value, and can refuse it")
		in := c.convert(n.item, path)
		if nullable && !n.item.nullable {
			in = object("anyOf", []any{in, object("type", "null")})
		}
		out.Append(in)
	case kindRecord:
		typ("object")
		if n.key.kind == kindEnum || len(n.key.checks) > 0 {
			out.Set("propertyNames", c.convert(n.key, path+"[key]"))
		}
		out.Set("additionalProperties", c.convert(n.item, path+"[]"))
		if n.key.kind == kindEnum && isRequired(n.item) {
			out.Set("required", n.key.values)
		}
	case kindObject:
		typ("object")
		props := new(ordered.Object)
		var required []string
		for _, f := range n.fields {
			props.Set(f.name, c.convert(f.node, join(path, f.name)))
			if isRequired(f.node) {
				required = append(required, f.name)
			}
		}
		out.Set("properties", props)
		if len(required) > 0 {
			out.Set("required", required)
		}
		if n.extra == rejectExtra {
			out.Set("additionalProperties", false)
		}
	}
	c.refinements(out, n, path)
	return out
}

func (c *JSONSchemas) union(out *ordered.Object, n *node, path string, nullable bool) {
	var variants []any
	mapping, named := new(ordered.Object), true
	for _, v := range n.union.variants {
		variants = append(variants, c.convert(v.node, path))
		obj := v.node
		for obj.kind == kindLazy {
			obj = nodeOf(obj.lazy())
		}
		if named = named && obj.meta.ID != ""; !named || n.union.discriminator == "" {
			continue
		}
		field := obj.fields[obj.field(n.union.discriminator)].node
		for field.kind == kindLazy {
			field = nodeOf(field.lazy())
		}
		for _, tag := range field.values {
			mapping.Set(tag.(string), c.prefix+obj.meta.ID)
		}
	}
	if nullable {
		variants = append(variants, object("type", "null"))
	}
	if n.union.discriminator == "" {
		out.Set("anyOf", variants)
		return
	}
	out.Set("oneOf", variants)
	// OpenAPI's discriminator can only refer to components.
	if named && strings.HasPrefix(c.prefix, "#/components/") {
		d := object("propertyName", n.union.discriminator)
		d.Set("mapping", mapping)
		out.Set("discriminator", d)
	}
}

func valueType(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case bool:
		return "boolean"
	case int64:
		return "integer"
	}
	return "number"
}

// setLengths sets the tightest of the size rules.
func setLengths(out *ordered.Object, n *node, minName, maxName string) {
	lo, hi := 0, math.MaxInt
	for _, ch := range n.checks {
		if ch.op == opMin || ch.op == opLength {
			lo = max(lo, int(ch.num))
		}
		if ch.op == opMax || ch.op == opLength {
			hi = min(hi, int(ch.num))
		}
	}
	if lo > 0 {
		out.Set(minName, lo)
	}
	if hi < math.MaxInt {
		out.Set(maxName, hi)
	}
}

func (c *JSONSchemas) stringRules(out *ordered.Object, n *node, path string) {
	var patterns, transforms []string
	for _, ch := range n.checks {
		switch ch.op {
		case opFormat:
			switch ch.str {
			case "url":
				out.Set("format", "uri")
			case "datetime":
				out.Set("format", "date-time")
				patterns = append(patterns, "Z$")
			case "datetimeoffset":
				out.Set("format", "date-time")
			case "time": // JSON Schema's "time" requires an offset
				patterns = append(patterns, timeRE.String())
			case "base64":
				out.Set("contentEncoding", "base64")
			default:
				out.Set("format", ch.str)
			}
		case opRegex:
			if !regexsyntax.IsPortable(ch.str) {
				out.Set("x-goflow-pattern", ch.str)
				c.limit("unrepresentable_pattern", path, "the pattern %q uses syntax that JSON Schema does not have", ch.str)
				continue
			}
			patterns = append(patterns, ch.str)
		case opStartsWith:
			patterns = append(patterns, "^"+regexp.QuoteMeta(ch.str))
		case opEndsWith:
			patterns = append(patterns, regexp.QuoteMeta(ch.str)+"$")
		case opIncludes:
			patterns = append(patterns, regexp.QuoteMeta(ch.str))
		case opTrim:
			transforms = append(transforms, "trim")
		case opLower:
			transforms = append(transforms, "toLowerCase")
		case opUpper:
			transforms = append(transforms, "toUpperCase")
		}
	}
	if len(transforms) > 0 {
		// The rules apply to the changed text, so a client that checks the
		// original could refuse what the server accepts.
		c.limit("transform", path, "the text is changed before it is checked: %s", strings.Join(transforms, ", "))
	}
	setLengths(out, n, "minLength", "maxLength")
	if len(patterns) == 1 {
		out.Set("pattern", patterns[0])
	} else if len(patterns) > 1 {
		all := make([]any, len(patterns))
		for i, p := range patterns {
			all[i] = object("pattern", p)
		}
		out.Set("allOf", all)
	}
	if len(transforms) > 0 {
		out.Set("x-goflow-transforms", transforms)
	}
}

func (c *JSONSchemas) intRules(out *ordered.Object, n *node) {
	lo, hi := n.min, n.max
	gt, lt := int64(math.MinInt64), int64(math.MaxInt64)
	var multiples []any
	for _, ch := range n.checks {
		switch ch.op {
		case opMin:
			lo = max(lo, ch.i)
		case opMax:
			hi = min(hi, ch.i)
		case opGt:
			gt = max(gt, ch.i)
		case opLt:
			lt = min(lt, ch.i)
		case opMultipleOf:
			multiples = append(multiples, ch.i)
		}
	}
	if n.min == math.MinInt32 {
		out.Set("format", "int32")
	} else {
		out.Set("format", "int64")
	}
	if lo > gt && lo > math.MinInt64 {
		out.Set("minimum", lo)
	}
	if hi < lt && hi < math.MaxInt64 {
		out.Set("maximum", hi)
	}
	if gt >= lo && gt > math.MinInt64 {
		out.Set("exclusiveMinimum", gt)
	}
	if lt <= hi && lt < math.MaxInt64 {
		out.Set("exclusiveMaximum", lt)
	}
	setMultiples(out, multiples)
}

func (c *JSONSchemas) numberRules(out *ordered.Object, n *node) {
	inf := math.Inf(1)
	lo, gt, hi, lt := -inf, -inf, inf, inf
	var multiples []any
	for _, ch := range n.checks {
		switch ch.op {
		case opMin:
			lo = max(lo, ch.num)
		case opMax:
			hi = min(hi, ch.num)
		case opGt:
			gt = max(gt, ch.num)
		case opLt:
			lt = min(lt, ch.num)
		case opMultipleOf:
			multiples = append(multiples, ch.num)
		}
	}
	if lo > gt {
		out.Set("minimum", lo)
	}
	if hi < lt {
		out.Set("maximum", hi)
	}
	if gt >= lo && gt > -inf {
		out.Set("exclusiveMinimum", gt)
	}
	if lt <= hi && lt < inf {
		out.Set("exclusiveMaximum", lt)
	}
	setMultiples(out, multiples)
}

func setMultiples(out *ordered.Object, multiples []any) {
	if len(multiples) == 1 {
		out.Set("multipleOf", multiples[0])
	} else if len(multiples) > 1 {
		all := make([]any, len(multiples))
		for i, m := range multiples {
			all[i] = object("multipleOf", m)
		}
		out.Set("allOf", all)
	}
}

// refinements lists custom rules by their messages, or as true if none of
// them has a fixed message.
func (c *JSONSchemas) refinements(out *ordered.Object, n *node, path string) {
	var texts []string
	found := false
	for _, ch := range n.checks {
		if ch.op != opRefine {
			continue
		}
		found = true
		if ch.msg.text != "" {
			texts = append(texts, ch.msg.text)
		}
	}
	if !found {
		return
	}
	c.limit("unrepresentable_refinement", path, "a custom rule cannot be expressed in JSON Schema")
	if len(texts) > 0 {
		out.Set("x-goflow-refinements", texts)
	} else {
		out.Set("x-goflow-refinements", true)
	}
}
