package z

import "math"

// maxSafeInt is the largest integer that JavaScript represents exactly.
const maxSafeInt = 1<<53 - 1

// IntSchema accepts whole numbers. As in Zod, 1.0 is a whole number.
type IntSchema struct{ common[IntSchema] }

func wrapInt(n *node) *IntSchema { return &IntSchema{common[IntSchema]{n, wrapInt}} }

func integer(lo, hi int64, origin string, msg []string) *IntSchema {
	return wrapInt(&node{kind: kindInt, min: lo, max: hi, origin: origin, msg: text(msg)})
}

// Int accepts whole numbers that JavaScript clients can represent exactly,
// which is a little less than the range of int64.
func Int(msg ...string) *IntSchema { return integer(-maxSafeInt, maxSafeInt, "int", msg) }

// Int32 accepts whole numbers in the range of int32.
func Int32(msg ...string) *IntSchema { return integer(math.MinInt32, math.MaxInt32, "number", msg) }

// Int64 accepts whole numbers in the range of int64. JavaScript clients
// cannot read numbers beyond the range of [Int] exactly.
func Int64(msg ...string) *IntSchema { return integer(math.MinInt64, math.MaxInt64, "int", msg) }

// Min sets the smallest value.
func (s *IntSchema) Min(v int64, msg ...string) *IntSchema {
	return s.check(check{op: opMin, i: v}, msg)
}

// Max sets the largest value.
func (s *IntSchema) Max(v int64, msg ...string) *IntSchema {
	return s.check(check{op: opMax, i: v}, msg)
}

// Gt requires a value greater than v.
func (s *IntSchema) Gt(v int64, msg ...string) *IntSchema {
	return s.check(check{op: opGt, i: v}, msg)
}

// Lt requires a value less than v.
func (s *IntSchema) Lt(v int64, msg ...string) *IntSchema {
	return s.check(check{op: opLt, i: v}, msg)
}

// Positive is Gt(0).
func (s *IntSchema) Positive(msg ...string) *IntSchema { return s.Gt(0, msg...) }

// Negative is Lt(0).
func (s *IntSchema) Negative(msg ...string) *IntSchema { return s.Lt(0, msg...) }

// Nonnegative is Min(0).
func (s *IntSchema) Nonnegative(msg ...string) *IntSchema { return s.Min(0, msg...) }

// Nonpositive is Max(0).
func (s *IntSchema) Nonpositive(msg ...string) *IntSchema { return s.Max(0, msg...) }

// MultipleOf requires a multiple of v, which must be positive.
func (s *IntSchema) MultipleOf(v int64, msg ...string) *IntSchema {
	return s.check(check{op: opMultipleOf, i: v}, msg)
}

// Default is used when an object field is absent.
func (s *IntSchema) Default(v int64) *IntSchema { return s.setDefault(v) }

// Refine adds a custom rule.
func (s *IntSchema) Refine(fn func(int64) bool, msg ...string) *IntSchema {
	return s.check(refineScalar(fn), msg)
}

// NumberSchema accepts numbers.
type NumberSchema struct{ common[NumberSchema] }

func wrapNumber(n *node) *NumberSchema { return &NumberSchema{common[NumberSchema]{n, wrapNumber}} }

// Number accepts numbers that fit float64.
func Number(msg ...string) *NumberSchema {
	return wrapNumber(&node{kind: kindNumber, msg: text(msg)})
}

// Min sets the smallest value.
func (s *NumberSchema) Min(v float64, msg ...string) *NumberSchema {
	return s.check(check{op: opMin, num: v}, msg)
}

// Max sets the largest value.
func (s *NumberSchema) Max(v float64, msg ...string) *NumberSchema {
	return s.check(check{op: opMax, num: v}, msg)
}

// Gt requires a value greater than v.
func (s *NumberSchema) Gt(v float64, msg ...string) *NumberSchema {
	return s.check(check{op: opGt, num: v}, msg)
}

// Lt requires a value less than v.
func (s *NumberSchema) Lt(v float64, msg ...string) *NumberSchema {
	return s.check(check{op: opLt, num: v}, msg)
}

// Positive is Gt(0).
func (s *NumberSchema) Positive(msg ...string) *NumberSchema { return s.Gt(0, msg...) }

// Negative is Lt(0).
func (s *NumberSchema) Negative(msg ...string) *NumberSchema { return s.Lt(0, msg...) }

// Nonnegative is Min(0).
func (s *NumberSchema) Nonnegative(msg ...string) *NumberSchema { return s.Min(0, msg...) }

// Nonpositive is Max(0).
func (s *NumberSchema) Nonpositive(msg ...string) *NumberSchema { return s.Max(0, msg...) }

// MultipleOf requires a multiple of v, which must be positive. Rounding
// errors are tolerated, so 0.3 is a multiple of 0.1.
func (s *NumberSchema) MultipleOf(v float64, msg ...string) *NumberSchema {
	return s.check(check{op: opMultipleOf, num: v}, msg)
}

// Default is used when an object field is absent.
func (s *NumberSchema) Default(v float64) *NumberSchema { return s.setDefault(v) }

// Refine adds a custom rule.
func (s *NumberSchema) Refine(fn func(float64) bool, msg ...string) *NumberSchema {
	return s.check(refineScalar(fn), msg)
}
