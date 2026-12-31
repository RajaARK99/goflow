package z

import (
	"encoding/json/jsontext"
	"slices"
)

func (w *walker) array(n *compiled) error {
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
		if count >= n.maxItems {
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
		if err := w.value(n.item); err != nil {
			return err
		}
		w.pop()
	}
	w.closeArray(n, count, start, aborted, issues)
	return nil
}

// closeArray checks an array of count items after they were written. The
// other arguments are the state before the array.
func (w *walker) closeArray(n *compiled, count, start, aborted, issues int) {
	w.writeByte(']')
	if count > n.maxItems { // the size is all that is reported
		w.issues, w.aborted = w.issues[:issues], aborted
	}
	for i := range n.checks {
		c := &n.checks[i]
		if c.op == opRefine {
			continue
		}
		if iss, ok := size(c, count); !ok {
			iss.Origin = "array"
			w.add(n, c.msg, iss, count > n.maxItems)
		}
	}
	w.refineRaw(n, start, aborted)
}

// unquoteName returns a key without quotes and escapes. The result is valid
// until the next call.
func (w *walker) unquoteName(raw []byte) (name []byte, err error) {
	w.name, err = jsontext.AppendUnquote(w.name[:0], raw)
	return w.name, err
}

// member starts a member of the object that begins at start. label is the
// quoted name with a colon.
func (w *walker) member(start int, label []byte) {
	if len(w.out) > start+1 {
		w.writeByte(',')
	}
	w.write(label)
}

func labelOf(name string) []byte {
	b, _ := jsontext.AppendQuote(nil, name) // names are valid text
	return append(b, ':')
}

// span is the range of the issues of one field.
type span struct{ field, from, to int }

func (w *walker) object(n *compiled) error {
	w.src.open()
	start, aborted, issues := len(w.out), w.aborted, len(w.issues)
	w.writeByte('{')
	flags := len(w.seen)
	w.seen = append(w.seen, n.unseen...)
	var spans []span // issues per field, to report them in field order
	var unknown []string

	var others nameSet // names that are not in w.seen
	next := 0          // most data has the fields in the order of the schema
	for first := true; ; first = false {
		if more, err := w.src.more('}', first); err != nil {
			return err
		} else if !more {
			break
		}
		i, ok := next, next < len(n.fields) && w.src.take(n.fields[next].label)
		var name []byte
		if ok {
			name = n.fields[next].label[1 : len(n.fields[next].label)-2]
		} else {
			raw, err := w.src.name()
			if err != nil {
				return err
			}
			if name, err = w.unquoteName(raw); err != nil {
				return err
			}
			i, ok = n.index[string(name)]
		}
		if ok {
			next = i + 1
		}
		text := ok && w.textIndex(n, i) >= 0
		if !ok || text {
			name := string(name)
			if text {
				name = n.fields[i].name // label may have escapes
			}
			if !w.src.trusted && !others.add(name) {
				return errSyntax
			}
			if n.extra == keepExtra && !text {
				w.member(start, labelOf(name))
				raw, err := w.src.skip()
				if err != nil {
					return err
				}
				w.write(raw)
				continue
			}
			if n.extra == rejectExtra && len(unknown) < maxIssues {
				unknown = append(unknown, name)
			}
			if _, err := w.src.skip(); err != nil {
				return err
			}
			continue
		}
		if w.seen[flags+i] {
			return errSyntax // a duplicate
		}
		w.seen[flags+i] = true
		w.member(start, n.fields[i].label)
		from := len(w.issues)
		if err := w.push(step{n.fields[i].name, -1}); err != nil {
			return err
		}
		if err := w.value(n.fields[i].node); err != nil {
			return err
		}
		w.pop()
		if len(w.issues) > from {
			spans = append(spans, span{i, from, len(w.issues)})
		}
	}

	for i := range n.fields {
		if w.seen[flags+i] {
			continue
		}
		f := n.fields[i].node
		at, in := step{n.fields[i].name, -1}, w.in
		if k := w.textIndex(n, i); k >= 0 {
			at.name, w.in = w.sources.fields[k].Key, w.sources.fields[k].In
			if w.text != nil {
				files, values := w.fieldText(f, k)
				if files != nil || values != nil {
					from := len(w.issues)
					w.member(start, n.fields[i].label)
					w.path = append(w.path, at)
					var err error
					if files != nil {
						err = w.fileValue(f, files)
					} else {
						err = w.textValue(f, values)
					}
					if err != nil {
						return err
					}
					w.pop()
					if len(w.issues) > from {
						spans = append(spans, span{i, from, len(w.issues)})
					}
					w.in = in
					continue
				}
			}
		}
		switch {
		case f.fallback != nil:
			if !w.output {
				w.member(start, n.fields[i].label)
				for _, c := range f.fallbackChoices {
					c.at += len(w.out)
					w.choices = append(w.choices, c)
				}
				w.out = append(w.out, f.fallback...)
			}
		case !f.isOptional():
			from := len(w.issues)
			w.member(start, n.fields[i].label)
			w.path = append(w.path, at)
			w.mismatch(f.target(), "undefined", nil, true)
			w.pop()
			if len(w.issues) > from {
				spans = append(spans, span{i, from, len(w.issues)})
			}
		}
		w.in = in
	}
	w.seen = w.seen[:flags]
	w.writeByte('}')

	if len(spans) > 1 && !slices.IsSortedFunc(spans, func(a, b span) int { return a.field - b.field }) {
		slices.SortFunc(spans, func(a, b span) int { return a.field - b.field })
		sorted := make([]Issue, 0, len(w.issues)-issues)
		for _, s := range spans {
			sorted = append(sorted, w.issues[s.from:s.to]...)
		}
		copy(w.issues[issues:], sorted)
	}
	if len(unknown) > 0 {
		w.add(n, message{}, Issue{Code: UnrecognizedKeys, Keys: unknown}, false)
	}
	if w.text != nil && n == w.root && len(w.path) == 0 && n.extra == rejectExtra {
		in := w.in
		for source, keys := range w.text.ExtraKeys() {
			if w.in = source; len(keys) > 0 {
				w.add(n, message{}, Issue{Code: UnrecognizedKeys, Keys: keys[:min(len(keys), maxIssues)]}, false)
			}
		}
		w.in = in
	}
	w.refineRaw(n, start, aborted)
	return nil
}

func (w *walker) record(n *compiled) error {
	w.src.open()
	start, aborted := len(w.out), w.aborted
	w.writeByte('{')
	seen := make([]bool, len(n.key.values))
	var unknown []string
	var names nameSet
	for first := true; ; first = false {
		if more, err := w.src.more('}', first); err != nil {
			return err
		} else if !more {
			break
		}
		raw, err := w.src.name()
		if err != nil {
			return err
		}
		b, err := w.unquoteName(raw)
		if err != nil {
			return err
		}
		name := string(b)
		if !w.src.trusted && !names.add(name) {
			return errSyntax
		}
		if n.key.kind == kindEnum {
			i := slices.Index(n.key.values, any(name))
			if i < 0 {
				if len(unknown) < maxIssues {
					unknown = append(unknown, name)
				}
				if _, err := w.src.skip(); err != nil {
					return err
				}
				continue
			}
			seen[i] = true
		} else if len(n.key.checks) > 0 {
			kw := walker{messages: w.messages}
			kw.string(n.key, name, nil)
			if len(kw.issues) > 0 {
				w.add(n, message{}, Issue{Code: InvalidKey, Origin: "record", Path: []any{name}, Issues: kw.issues}, true)
				if _, err := w.src.skip(); err != nil {
					return err
				}
				continue
			}
		}
		w.member(start, labelOf(name))
		if err := w.push(step{name, -1}); err != nil {
			return err
		}
		if err := w.value(n.item); err != nil {
			return err
		}
		w.pop()
	}
	for i, ok := range seen {
		if ok || n.item.isOptional() {
			continue
		}
		name := n.key.values[i].(string)
		w.member(start, labelOf(name))
		w.path = append(w.path, step{name, -1})
		w.mismatch(n.item.target(), "undefined", nil, true)
		w.pop()
	}
	w.writeByte('}')
	if len(unknown) > 0 {
		w.add(n, message{}, Issue{Code: UnrecognizedKeys, Keys: unknown}, false)
	}
	w.refineRaw(n, start, aborted)
	return nil
}
