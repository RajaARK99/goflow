package route

import (
	"errors"
	"strings"
)

// ErrDuplicate reports two patterns that match the same paths.
var ErrDuplicate = errors.New("duplicate route")

// Tree is a radix tree of patterns. It must not be modified while it is
// being searched; after the last Insert it is safe for concurrent use.
//
// At every segment a literal is preferred to a parameter, and a parameter to
// a wildcard, whatever the insertion order.
type Tree[T any] struct {
	root node[T]
}

type node[T any] struct {
	prefix   string // literal text consumed on entering this node
	index    string // first byte of each child's prefix
	children []*node[T]
	param    *node[T]
	wildcard *T
	value    *T
}

// Insert adds a value. If a pattern with the same shape exists, Insert
// returns its value and ErrDuplicate.
func (t *Tree[T]) Insert(p Pattern, v *T) (existing *T, err error) {
	n := &t.root
	for _, tk := range p.tokens {
		switch tk.kind {
		case literal:
			n = n.literal(tk.text)
		case param:
			if n.param == nil {
				n.param = new(node[T])
			}
			n = n.param
		case wildcard:
			return set(&n.wildcard, v)
		}
	}
	return set(&n.value, v)
}

func set[T any](slot **T, v *T) (*T, error) {
	if *slot != nil {
		return *slot, ErrDuplicate
	}
	*slot = v
	return nil, nil
}

// literal returns the node reached from n by text, creating or splitting
// nodes as needed.
func (n *node[T]) literal(text string) *node[T] {
	for text != "" {
		i := strings.IndexByte(n.index, text[0])
		if i < 0 {
			c := &node[T]{prefix: text}
			n.index += text[:1]
			n.children = append(n.children, c)
			return c
		}
		c := n.children[i]
		k := commonPrefix(c.prefix, text)
		if k < len(c.prefix) {
			parent := &node[T]{prefix: c.prefix[:k], index: c.prefix[k : k+1], children: []*node[T]{c}}
			c.prefix = c.prefix[k:]
			n.children[i] = parent
			c = parent
		}
		n, text = c, text[k:]
	}
	return n
}

func commonPrefix(a, b string) int {
	n := min(len(a), len(b))
	for i := range n {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

// Find returns the best match for a path produced by Normalize, or nil. The
// parameter values are appended to vals.
func (t *Tree[T]) Find(path string, vals []string) (*T, []string) {
	return t.root.find(path, vals)
}

func (n *node[T]) find(path string, vals []string) (*T, []string) {
	if path == "" {
		return n.value, vals
	}
	if i := strings.IndexByte(n.index, path[0]); i >= 0 {
		c := n.children[i]
		if strings.HasPrefix(path, c.prefix) {
			if v, out := c.find(path[len(c.prefix):], vals); v != nil {
				return v, out
			}
		}
	}
	if n.param != nil {
		end := strings.IndexByte(path, '/')
		if end < 0 {
			end = len(path)
		}
		if end > 0 {
			if v, out := n.param.find(path[end:], append(vals, path[:end])); v != nil {
				return v, out
			}
		}
	}
	if n.wildcard != nil {
		return n.wildcard, append(vals, path)
	}
	return nil, vals
}
