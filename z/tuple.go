package z

import "slices"

// TupleSchema accepts arrays with a schema for each position.
type TupleSchema struct{ common[TupleSchema] }

func wrapTuple(n *node) *TupleSchema { return &TupleSchema{common[TupleSchema]{n, wrapTuple}} }

// Tuple accepts an array with exactly these items. The Go type is an array or
// a slice whose elements can hold all of them, such as [2]float64 or []any.
func Tuple(items []Schema, msg ...string) *TupleSchema {
	n := &node{kind: kindTuple, msg: text(msg)}
	for i, s := range items {
		item := nodeOf(s)
		if item.optional || item.fallback != nil {
			n.problem("item %d of a tuple is optional or has a default", i)
		}
		n.items = append(n.items, item)
	}
	if len(items) == 0 {
		n.problem("a tuple needs items")
	}
	return wrapTuple(n)
}

// Refine adds a rule about the tuple as a whole. T is the Go type that it is
// decoded into for fn.
func (s *TupleSchema) Refine[T any](fn func(T) bool, msg ...string) *TupleSchema {
	return s.check(refineDecoded(fn), msg)
}

func (w *walker) tuple(n *compiled) error {
	w.src.open()
	start, aborted, issues := len(w.out), w.aborted, len(w.issues)
	w.writeByte('[')
	count := 0
	for ; ; count++ {
		if more, err := w.src.more(']', count == 0); err != nil {
			return err
		} else if !more {
			break
		}
		if count >= len(n.items) {
			if _, err := w.src.skip(); err != nil {
				return err
			}
			continue
		}
		if count > 0 {
			w.writeByte(',')
		}
		if err := w.push(step{index: count}); err != nil {
			return err
		}
		if err := w.value(n.items[count]); err != nil {
			return err
		}
		w.pop()
	}
	w.writeByte(']')
	if want := len(n.items); count != want {
		iss := Issue{Code: TooBig, Maximum: want, Inclusive: true, Origin: "array"}
		if count < want { // as in Zod, the items are not reported then
			iss = Issue{Code: TooSmall, Minimum: want, Inclusive: true, Origin: "array"}
			w.issues = w.issues[:min(issues, len(w.issues))]
		}
		found := slices.Clone(w.issues[min(issues, len(w.issues)):])
		w.issues = w.issues[:min(issues, len(w.issues))]
		w.add(n, message{}, iss, true)
		w.issues = append(w.issues, found[:min(len(found), maxIssues-len(w.issues))]...)
	}
	w.refineRaw(n, start, aborted)
	return nil
}
