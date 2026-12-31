package z

import (
	stdjson "encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/RajaARK99/goflow/internal/ordered"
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
