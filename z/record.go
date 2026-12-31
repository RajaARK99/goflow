package z

// RecordSchema accepts objects with arbitrary keys.
type RecordSchema struct{ common[RecordSchema] }

func wrapRecord(n *node) *RecordSchema { return &RecordSchema{common[RecordSchema]{n, wrapRecord}} }

// Record accepts an object whose keys and values satisfy the schemas. key
// must be a [String] or an [Enum] of strings; an enum requires every one of
// its values to be present.
func Record(key, value Schema, msg ...string) *RecordSchema {
	n := &node{kind: kindRecord, key: nodeOf(key), item: nodeOf(value), msg: text(msg)}
	switch k := n.key; k.kind {
	case kindString:
		for _, c := range k.checks {
			if c.op == opTrim || c.op == opLower || c.op == opUpper || c.str == "url" {
				n.problem("a record key must not be changed by its schema")
			}
		}
	case kindEnum:
		for _, v := range k.values {
			if _, ok := v.(string); !ok {
				n.problem("a record key must be text")
			}
		}
	default:
		n.problem("a record key must be a String or an Enum of strings")
	}
	return wrapRecord(n)
}

// Refine adds a rule about the record as a whole. T is the Go type that the
// record is decoded into for fn.
func (s *RecordSchema) Refine[T any](fn func(T) bool, msg ...string) *RecordSchema {
	return s.check(refineDecoded(fn), msg)
}
