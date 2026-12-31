package z

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"sync"
	"unicode/utf8"
)

// compiled is a checked schema. It is shared by concurrent walks and must not
// be modified.
type compiled struct {
	*node
	fields   []compiledField
	index    map[string]int
	unseen   []bool // one false per field
	key      *compiled
	item     *compiled   // also the target of kindLazy
	items    []*compiled // of kindTuple, or the variants of kindUnion
	maxItems int
	refined  bool   // has refinements
	readsRaw bool   // root only: a refinement below needs the canonical form
	fallback []byte // canonical default
	// bytesOnly: accepts can apply all rules of a kindString.
	bytesOnly bool

	// kindUnion with a discriminator: its label, the variant of each of its
	// values, and all values.
	label   []byte
	tags    map[string]int
	options []any

	fallbackChoices []choice
	// Root only.
	decodings *sync.Pool // nil without unions and transforms
	oneWay    bool       // has a transform
}

type compiledField struct {
	name  string
	label []byte // the quoted name and a colon
	node  *compiled
}

// target follows lazy references.
func (n *compiled) target() *compiled {
	for n.kind == kindLazy {
		n = n.item
	}
	return n
}

// value follows lazy references and transforms.
func (n *compiled) value() *compiled {
	for n.kind == kindLazy || n.kind == kindTransform {
		n = n.item
	}
	return n
}

func (n *compiled) isOptional() bool {
	return n.optional || n.kind == kindLazy && n.target().optional
}

func (n *compiled) acceptsNull() bool {
	return n.nullable || n.kind == kindAny || n.kind == kindLazy && n.target().acceptsNull()
}

type compiler struct {
	memo map[*node]*compiled
	errs []error
}

func (c *compiler) fail(path string, err error) {
	if path == "" {
		path = "schema"
	}
	c.errs = append(c.errs, fmt.Errorf("%s: %w", path, err))
}

// maxSchemaDepth stops a Lazy function that builds a new schema on each call.
const maxSchemaDepth = 200

func (c *compiler) compile(n *node, path string, depth int) *compiled {
	if done := c.memo[n]; done != nil {
		return done
	}
	out := &compiled{node: n, maxItems: math.MaxInt, fallback: n.fallback}
	c.memo[n] = out
	if depth > maxSchemaDepth {
		c.fail(path[:min(len(path), 40)]+"...", errors.New("nested too deeply; a Lazy function must return the same schema every time"))
		return out
	}
	for _, err := range n.problems {
		c.fail(path, err)
	}
	if n.fallback != nil && n.optional {
		c.fail(path, errors.New("a schema with a default is always optional; remove Optional"))
	}
	c.checks(out, path)

	switch n.kind {
	case kindArray:
		out.item = c.compile(n.item, path+"[]", depth+1)
	case kindTransform:
		out.item = c.compile(n.item, path, depth+1)
	case kindTuple:
		for i, item := range n.items {
			out.items = append(out.items, c.compile(item, fmt.Sprintf("%s[%d]", path, i), depth+1))
		}
	case kindUnion:
		for _, v := range n.union.variants {
			if v.node != nil {
				out.items = append(out.items, c.compile(v.node, path, depth+1))
			}
		}
	case kindRecord:
		out.key = c.compile(n.key, path+"[key]", depth+1)
		out.item = c.compile(n.item, path+"[]", depth+1)
	case kindObject:
		out.index = make(map[string]int, len(n.fields))
		out.unseen = make([]bool, len(n.fields))
		for i, f := range n.fields {
			p := f.name
			if path != "" {
				p = path + "." + f.name
			}
			if _, dup := out.index[f.name]; dup {
				c.fail(p, errors.New("field is declared twice"))
			}
			if !utf8.ValidString(f.name) {
				c.fail(p, errors.New("field name is not valid UTF-8"))
			}
			out.index[f.name] = i
			out.fields = append(out.fields, compiledField{f.name, labelOf(f.name), c.compile(f.node, p, depth+1)})
		}
	case kindLazy:
		var s Schema
		if n.lazy != nil {
			s = n.lazy()
		}
		out.item = c.compile(nodeOf(s), path, depth+1)
	}
	return out
}

// checks finds rules that cannot be satisfied or evaluated.
func (c *compiler) checks(n *compiled, path string) {
	n.bytesOnly = !slices.ContainsFunc(n.checks, func(ch check) bool {
		sized := ch.op == opMin || ch.op == opMax || ch.op == opLength
		return !sized && ch.op != opRegex && (ch.op != opFormat || ch.str != "email")
	})
	lo, hi := math.Inf(-1), math.Inf(1)
	for i := range n.checks {
		ch := &n.checks[i]
		v := ch.num
		if n.kind == kindInt {
			v = float64(ch.i)
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			c.fail(path, errors.New("a limit must be a finite number"))
		}
		sized := n.kind == kindString || n.kind == kindArray || n.kind == kindFile
		switch ch.op {
		case opMin, opMax, opLength:
			if sized && v < 0 {
				c.fail(path, errors.New("a length must not be negative"))
			}
			if ch.op != opMax {
				lo = max(lo, v)
			}
			if ch.op != opMin {
				hi = min(hi, v)
				if n.kind == kindArray {
					n.maxItems = min(n.maxItems, int(v))
				}
			}
		case opGt:
			lo = max(lo, v)
		case opLt:
			hi = min(hi, v)
		case opMultipleOf:
			if v <= 0 {
				c.fail(path, errors.New("MultipleOf needs a positive number"))
			}
		case opRefine:
			n.refined = true
			if ch.refine.nilF {
				c.fail(path, errors.New("refinement function is nil"))
			}
		}
	}
	if lo > hi {
		c.fail(path, fmt.Errorf("the smallest allowed value or length %v is above the largest %v", lo, hi))
	}
}

// lazyCycles finds Lazy schemas that only lead to each other.
func (c *compiler) lazyCycles() {
	for _, n := range c.memo {
		seen := map[*compiled]bool{}
		for n != nil && n.kind == kindLazy {
			if seen[n] {
				c.errs = append(c.errs, errors.New("a Lazy schema refers only to itself"))
				return
			}
			seen[n] = true
			n = n.item
		}
	}
}

// defaults checks that every default satisfies its schema, and stores its
// canonical form.
func (c *compiler) defaults(decodings *sync.Pool) {
	for _, out := range c.memo {
		out.decodings = decodings // any of them can be a root here
	}
	for n, out := range c.memo {
		if n.fallback == nil {
			continue
		}
		w := new(walker)
		if err := w.run(out, n.fallback); err != nil || w.found > 0 {
			c.errs = append(c.errs, fmt.Errorf("default %s: %w", n.fallback, cmp.Or[error](err, &Error{w.issues})))
		} else {
			out.fallback, out.fallbackChoices = w.out, w.choices
		}
	}
}

// compileFor compiles s and checks it against t.
func compileFor(s Schema, t reflect.Type, cfg compileConfig) (*compiled, error) {
	c := compiler{memo: map[*node]*compiled{}}
	root := c.compile(nodeOf(s), "", 0)
	c.lazyCycles()
	if len(c.errs) == 0 {
		for n, out := range c.memo {
			if n.kind == kindUnion {
				c.compileUnion(out, "union")
			}
		}
	}
	if len(c.errs) == 0 && (root.isOptional() || root.fallback != nil) {
		c.fail("", errors.New("only object fields can be optional or have a default"))
	}
	if len(c.errs) == 0 {
		c.sources(root, cfg.sources)
		if !cfg.documentOnly {
			c.files(root, cfg.sources)
		}
		c.defaults(newDecodings(c.memo))
		b := binder{c: &c, seen: map[binding]bool{}, output: cfg.output, documentOnly: cfg.documentOnly}
		b.bind(root, t, "")
		b.refinements()
		for _, n := range c.memo {
			root.readsRaw = root.readsRaw || n.refined && n.kind >= kindAny
			root.oneWay = root.oneWay || n.kind == kindTransform || n.kind == kindFile
		}
	}
	if len(c.errs) > 0 {
		return nil, fmt.Errorf("z: invalid schema for %v:\n%w", t, errors.Join(c.errs...))
	}
	return root, nil
}
