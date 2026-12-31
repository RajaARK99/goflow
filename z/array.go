package z

// ArraySchema accepts JSON arrays.
type ArraySchema struct{ common[ArraySchema] }

func wrapArray(n *node) *ArraySchema { return &ArraySchema{common[ArraySchema]{n, wrapArray}} }

// Array accepts an array whose items all satisfy item.
func Array(item Schema, msg ...string) *ArraySchema {
	return wrapArray(&node{kind: kindArray, item: nodeOf(item), msg: text(msg)})
}

// Min sets the smallest number of items.
func (s *ArraySchema) Min(n int, msg ...string) *ArraySchema {
	return s.check(check{op: opMin, num: float64(n)}, msg)
}

// Max sets the largest number of items. The items of a longer array are not
// examined.
func (s *ArraySchema) Max(n int, msg ...string) *ArraySchema {
	return s.check(check{op: opMax, num: float64(n)}, msg)
}

// Length sets the exact number of items.
func (s *ArraySchema) Length(n int, msg ...string) *ArraySchema {
	return s.check(check{op: opLength, num: float64(n)}, msg)
}

// Nonempty is Min(1).
func (s *ArraySchema) Nonempty(msg ...string) *ArraySchema { return s.Min(1, msg...) }

// Default is used when an object field is absent.
func (s *ArraySchema) Default(v any) *ArraySchema { return s.setDefault(v) }

// Refine adds a rule about the array as a whole. T is the Go type that the
// array is decoded into for fn.
func (s *ArraySchema) Refine[T any](fn func(T) bool, msg ...string) *ArraySchema {
	return s.check(refineDecoded(fn), msg)
}

// SuperRefine adds a rule that can report several issues.
func (s *ArraySchema) SuperRefine[T any](fn func(v T, ctx *RefineCtx)) *ArraySchema {
	return s.check(superRefine(fn), nil)
}
