package z

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"

	"github.com/RajaARK99/goflow/internal/ordered"
)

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
