package z

import (
	"bytes"
	"errors"
	"slices"
)

var errTooComplex = errors.New("too much work for the unions of the schema")

// spend limits the work for data that is read more than once, because nested
// unions could multiply it.
func (w *walker) spend(n int) error {
	const attempt = 64 // what starting again costs, in bytes
	if w.reread += n + attempt; w.reread > 16*len(w.src.data)+1<<18 {
		return errTooComplex
	}
	return nil
}

func (w *walker) union(n *compiled, kind byte) error {
	start, aborted := len(w.out), w.aborted
	var err error
	if n.union.discriminator != "" {
		err = w.discriminated(n, kind)
	} else {
		err = w.anyVariant(n, kind)
	}
	if err == nil {
		w.refineRaw(n, start, aborted)
	}
	return err
}

func (w *walker) discriminated(n *compiled, kind byte) error {
	if kind != '{' {
		received := map[byte]string{'"': "string", '0': "number", 't': "boolean", 'f': "boolean", '[': "array", 'n': "null"}[kind]
		w.mismatch(n, received, nil, false)
		_, err := w.src.skip()
		return err
	}
	tag, err := w.peek(n)
	if err != nil {
		return err
	}
	i, ok := n.tags[string(tag)]
	if !ok {
		w.add(n, message{}, Issue{Code: InvalidUnion, Path: []any{n.union.discriminator}, Discriminator: n.union.discriminator, Options: n.options}, true)
		w.write(null)
		_, err := w.src.skip()
		return err
	}
	w.choose(choice{typ: n.union.typ, variant: &n.union.variants[i]})
	return w.value(n.items[i])
}

// peek returns the text of the discriminator without consuming anything. It
// is empty if there is none.
func (w *walker) peek(n *compiled) ([]byte, error) {
	src := w.src // a copy
	src.open()
	for first := true; ; first = false {
		more, err := src.more('}', first)
		if err != nil || !more {
			return nil, err
		}
		found := src.take(n.label)
		if !found {
			raw, err := src.name()
			if err != nil {
				return nil, err
			}
			name, err := w.unquoteName(raw)
			if err != nil {
				return nil, err
			}
			found = string(name) == n.union.discriminator
		}
		if !found {
			from := src.pos
			if _, err := src.skip(); err != nil {
				return nil, err
			}
			if err := w.spend(src.pos - from); err != nil {
				return nil, err
			}
			continue
		}
		if src.kind() != '"' {
			return nil, nil
		}
		raw, err := src.scalar('"')
		if err != nil {
			return nil, err
		}
		if bytes.IndexByte(raw, '\\') < 0 {
			return raw[1 : len(raw)-1], nil
		}
		return w.unquoteName(raw)
	}
}

// state is what a walk has to restore to read a value again.
type state struct {
	src                scanner
	out, choices, seen int
	aborted            int
	issues             []Issue
}

func (w *walker) state() state {
	return state{w.src, len(w.out), len(w.choices), len(w.seen), w.aborted, w.issues}
}

func (w *walker) restore(s state) {
	w.src, w.out, w.choices, w.seen, w.aborted, w.issues = s.src, w.out[:s.out], w.choices[:s.choices], w.seen[:s.seen], s.aborted, s.issues
}

func (w *walker) anyVariant(n *compiled, kind byte) error {
	before, foundBefore := w.state(), w.found
	all := make([][]Issue, len(n.items))
	var almost *attempt // the variant that only breaks a rule
	count := 0
	// try reads the value as variant i. Every variant is tried at most once,
	// because the work would double with each level of nested unions.
	try := func(i int) (ok bool, err error) {
		w.restore(before)
		w.issues = nil
		found := w.found
		w.choose(choice{typ: n.union.typ, variant: &n.union.variants[i]})
		if err := w.value(n.items[i]); err != nil {
			return false, err
		}
		if w.found == found {
			w.issues, w.found = before.issues, foundBefore // the failures do not matter
			return true, nil
		}
		if err := w.spend(w.src.pos - before.src.pos); err != nil {
			return false, err
		}
		if w.aborted == before.aborted {
			if count++; count == 1 {
				almost = &attempt{slices.Clone(w.out[before.out:]), slices.Clone(w.choices[before.choices:]), w.issues}
			}
		}
		all[i] = w.relative(w.issues)
		return false, nil
	}

	// Most variants can be left out without looking at the whole value.
	for _, likely := range []bool{true, false} {
		for i, item := range n.items {
			if item.mayAccept(kind) != likely {
				continue
			}
			if ok, err := try(i); ok || err != nil {
				return err
			}
		}
	}

	end := w.src
	w.restore(before)
	w.src = end
	if count == 1 { // the sender probably meant this one
		w.out = append(w.out, almost.out...)
		w.choices = append(w.choices, almost.choices...)
		w.issues = append(w.issues, almost.issues[:min(len(almost.issues), maxIssues-len(w.issues))]...)
		return nil
	}
	if w.found > maxFound {
		all = nil
	}
	w.add(n, message{}, Issue{Code: InvalidUnion, Errors: all}, true)
	w.write(null)
	return nil
}

// attempt is what reading a value as one variant gave.
type attempt struct {
	out     []byte
	choices []choice
	issues  []Issue
}

// relative returns issues with paths that start at the current value.
func (w *walker) relative(issues []Issue) []Issue {
	out := slices.Clone(issues)
	for i := range out {
		out[i].Path = out[i].Path[min(len(w.path), len(out[i].Path)):]
	}
	return out
}

// mayAccept reports whether values that start with kind can satisfy n.
func (n *compiled) mayAccept(kind byte) bool {
	n = n.target()
	switch n.kind {
	case kindString:
		return kind == '"'
	case kindInt, kindNumber:
		return kind == '0'
	case kindBool:
		return kind == 't' || kind == 'f'
	case kindArray, kindTuple:
		return kind == '['
	case kindObject, kindRecord:
		return kind == '{'
	case kindEnum:
		return kind != '{' && kind != '['
	}
	return true
}

// missingUnion reports an absent value for every variant.
func (w *walker) missingUnion(n *compiled, received string, input any, missing bool) {
	before := w.state()
	all := make([][]Issue, len(n.items))
	for i, item := range n.items {
		w.issues = nil
		w.mismatch(item.target(), received, input, missing)
		all[i] = w.relative(w.issues)
	}
	w.restore(before)
	w.add(n, message{}, Issue{Code: InvalidUnion, Errors: all, Missing: missing}, true)
	w.write(null)
}
