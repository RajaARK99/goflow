package z

import (
	"encoding/json/v2"
	"slices"
)

// refine runs the refinements of a scalar.
func (w *walker) refine(n *compiled, v any) {
	for i := range n.checks {
		w.runRefinement(n, &n.checks[i], v)
	}
}

func (w *walker) runRefinement(n *compiled, c *check, v any) {
	for _, iss := range c.refine.run(v) {
		if len(c.path) > 0 {
			iss.Path = append(slices.Clone(c.path), iss.Path...)
		}
		w.add(n, c.msg, iss, false)
	}
}

// refineRaw runs refinements that need the value decoded, unless a part of it
// has the wrong type. Those of the root run later, on the final value.
func (w *walker) refineRaw(n *compiled, start, aborted int) {
	if !n.refined || w.aborted > aborted {
		return
	}
	if len(w.path) == 0 && n == w.root {
		w.rootRaw = w.out[start:]
		return
	}
	w.refineDecoded(n, w.out[start:], start, nil)
}

// refineDecoded runs the refinements of n. final is the decoded value if its
// type may fit, or nil. raw starts at base in the canonical form.
func (w *walker) refineDecoded(n *compiled, raw []byte, base int, final any) {
	for i := range n.checks {
		c := &n.checks[i]
		if c.op != opRefine {
			continue
		}
		v := final
		if !c.refine.accepts(final) {
			var err error
			if w.decode(base, func(opts json.Options) { v, err = c.refine.decode(raw, opts) }); err != nil {
				// Text can fail to decode into types such as time.Time. That
				// was reported already, or is an issue now.
				if len(w.issues) == 0 {
					w.add(n, c.msg, Issue{Code: Custom}, false)
				}
				continue
			}
		}
		w.runRefinement(n, c, v)
	}
}
