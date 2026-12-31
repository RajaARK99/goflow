package z

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/RajaARK99/goflow/internal/ordered"
	"github.com/RajaARK99/goflow/internal/regexsyntax"
)

// rules returns what n accepts. path is where limitations are reported.
func (c *JSONSchemas) rules(n *node, path string, nullable bool) *ordered.Object {
	out := new(ordered.Object)
	typ := func(name string) {
		if nullable {
			out.Set("type", []string{name, "null"})
		} else {
			out.Set("type", name)
		}
	}
	switch n.kind {
	case kindString:
		typ("string")
		c.stringRules(out, n, path)
	case kindBool:
		typ("boolean")
	case kindInt:
		typ("integer")
		c.intRules(out, n)
	case kindNumber:
		typ("number")
		out.Set("format", "double")
		c.numberRules(out, n)
	case kindEnum:
		typ(valueType(n.values[0]))
		switch {
		case nullable:
			out.Set("enum", append(slices.Clone(n.values), nil))
		case len(n.values) == 1:
			out.Set("const", n.values[0])
		default:
			out.Set("enum", n.values)
		}
	case kindArray:
		typ("array")
		out.Set("items", c.convert(n.item, path+"[]"))
		setLengths(out, n, "minItems", "maxItems")
	case kindFile:
		typ("string")
		out.Set("format", "binary")
		types, minSize, maxSize := fileRules(n)
		if len(types) == 1 && !strings.Contains(types[0], "*") {
			out.Set("contentMediaType", types[0])
		}
		// Not minLength and maxLength, which count characters.
		if minSize > 0 {
			out.Set("x-goflow-minSize", minSize)
		}
		if maxSize >= 0 {
			out.Set("x-goflow-maxSize", maxSize)
		}
	case kindTuple:
		typ("array")
		items := make([]any, len(n.items))
		for i, item := range n.items {
			items[i] = c.convert(item, fmt.Sprintf("%s[%d]", path, i))
		}
		out.Set("prefixItems", items)
		out.Set("items", false)
		out.Set("minItems", len(items))
		out.Set("maxItems", len(items))
	case kindUnion:
		c.union(out, n, path, nullable)
	case kindTransform:
		c.limit("transform", path, "a function converts the value, and can refuse it")
		in := c.convert(n.item, path)
		if nullable && !n.item.nullable {
			in = object("anyOf", []any{in, object("type", "null")})
		}
		out.Append(in)
	case kindRecord:
		typ("object")
		if n.key.kind == kindEnum || len(n.key.checks) > 0 {
			out.Set("propertyNames", c.convert(n.key, path+"[key]"))
		}
		out.Set("additionalProperties", c.convert(n.item, path+"[]"))
		if n.key.kind == kindEnum && isRequired(n.item) {
			out.Set("required", n.key.values)
		}
	case kindObject:
		typ("object")
		props := new(ordered.Object)
		var required []string
		for _, f := range n.fields {
			props.Set(f.name, c.convert(f.node, join(path, f.name)))
			if isRequired(f.node) {
				required = append(required, f.name)
			}
		}
		out.Set("properties", props)
		if len(required) > 0 {
			out.Set("required", required)
		}
		if n.extra == rejectExtra {
			out.Set("additionalProperties", false)
		}
	}
	c.refinements(out, n, path)
	return out
}

func (c *JSONSchemas) union(out *ordered.Object, n *node, path string, nullable bool) {
	var variants []any
	mapping, named := new(ordered.Object), true
	for _, v := range n.union.variants {
		variants = append(variants, c.convert(v.node, path))
		obj := v.node
		for obj.kind == kindLazy {
			obj = nodeOf(obj.lazy())
		}
		if named = named && obj.meta.ID != ""; !named || n.union.discriminator == "" {
			continue
		}
		field := obj.fields[obj.field(n.union.discriminator)].node
		for field.kind == kindLazy {
			field = nodeOf(field.lazy())
		}
		for _, tag := range field.values {
			mapping.Set(tag.(string), c.prefix+obj.meta.ID)
		}
	}
	if nullable {
		variants = append(variants, object("type", "null"))
	}
	if n.union.discriminator == "" {
		out.Set("anyOf", variants)
		return
	}
	out.Set("oneOf", variants)
	// OpenAPI's discriminator can only refer to components.
	if named && strings.HasPrefix(c.prefix, "#/components/") {
		d := object("propertyName", n.union.discriminator)
		d.Set("mapping", mapping)
		out.Set("discriminator", d)
	}
}

func valueType(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case bool:
		return "boolean"
	case int64:
		return "integer"
	}
	return "number"
}

// setLengths sets the tightest of the size rules.
func setLengths(out *ordered.Object, n *node, minName, maxName string) {
	lo, hi := 0, math.MaxInt
	for _, ch := range n.checks {
		if ch.op == opMin || ch.op == opLength {
			lo = max(lo, int(ch.num))
		}
		if ch.op == opMax || ch.op == opLength {
			hi = min(hi, int(ch.num))
		}
	}
	if lo > 0 {
		out.Set(minName, lo)
	}
	if hi < math.MaxInt {
		out.Set(maxName, hi)
	}
}

func (c *JSONSchemas) stringRules(out *ordered.Object, n *node, path string) {
	var patterns, transforms []string
	for _, ch := range n.checks {
		switch ch.op {
		case opFormat:
			switch ch.str {
			case "url":
				out.Set("format", "uri")
			case "datetime":
				out.Set("format", "date-time")
				patterns = append(patterns, "Z$")
			case "datetimeoffset":
				out.Set("format", "date-time")
			case "time": // JSON Schema's "time" requires an offset
				patterns = append(patterns, timeRE.String())
			case "base64":
				out.Set("contentEncoding", "base64")
			default:
				out.Set("format", ch.str)
			}
		case opRegex:
			if !regexsyntax.IsPortable(ch.str) {
				out.Set("x-goflow-pattern", ch.str)
				c.limit("unrepresentable_pattern", path, "the pattern %q uses syntax that JSON Schema does not have", ch.str)
				continue
			}
			patterns = append(patterns, ch.str)
		case opStartsWith:
			patterns = append(patterns, "^"+regexp.QuoteMeta(ch.str))
		case opEndsWith:
			patterns = append(patterns, regexp.QuoteMeta(ch.str)+"$")
		case opIncludes:
			patterns = append(patterns, regexp.QuoteMeta(ch.str))
		case opTrim:
			transforms = append(transforms, "trim")
		case opLower:
			transforms = append(transforms, "toLowerCase")
		case opUpper:
			transforms = append(transforms, "toUpperCase")
		}
	}
	if len(transforms) > 0 {
		// The rules apply to the changed text, so a client that checks the
		// original could refuse what the server accepts.
		c.limit("transform", path, "the text is changed before it is checked: %s", strings.Join(transforms, ", "))
	}
	setLengths(out, n, "minLength", "maxLength")
	if len(patterns) == 1 {
		out.Set("pattern", patterns[0])
	} else if len(patterns) > 1 {
		all := make([]any, len(patterns))
		for i, p := range patterns {
			all[i] = object("pattern", p)
		}
		out.Set("allOf", all)
	}
	if len(transforms) > 0 {
		out.Set("x-goflow-transforms", transforms)
	}
}

func (c *JSONSchemas) intRules(out *ordered.Object, n *node) {
	lo, hi := n.min, n.max
	gt, lt := int64(math.MinInt64), int64(math.MaxInt64)
	var multiples []any
	for _, ch := range n.checks {
		switch ch.op {
		case opMin:
			lo = max(lo, ch.i)
		case opMax:
			hi = min(hi, ch.i)
		case opGt:
			gt = max(gt, ch.i)
		case opLt:
			lt = min(lt, ch.i)
		case opMultipleOf:
			multiples = append(multiples, ch.i)
		}
	}
	if n.min == math.MinInt32 {
		out.Set("format", "int32")
	} else {
		out.Set("format", "int64")
	}
	if lo > gt && lo > math.MinInt64 {
		out.Set("minimum", lo)
	}
	if hi < lt && hi < math.MaxInt64 {
		out.Set("maximum", hi)
	}
	if gt >= lo && gt > math.MinInt64 {
		out.Set("exclusiveMinimum", gt)
	}
	if lt <= hi && lt < math.MaxInt64 {
		out.Set("exclusiveMaximum", lt)
	}
	setMultiples(out, multiples)
}

func (c *JSONSchemas) numberRules(out *ordered.Object, n *node) {
	inf := math.Inf(1)
	lo, gt, hi, lt := -inf, -inf, inf, inf
	var multiples []any
	for _, ch := range n.checks {
		switch ch.op {
		case opMin:
			lo = max(lo, ch.num)
		case opMax:
			hi = min(hi, ch.num)
		case opGt:
			gt = max(gt, ch.num)
		case opLt:
			lt = min(lt, ch.num)
		case opMultipleOf:
			multiples = append(multiples, ch.num)
		}
	}
	if lo > gt {
		out.Set("minimum", lo)
	}
	if hi < lt {
		out.Set("maximum", hi)
	}
	if gt >= lo && gt > -inf {
		out.Set("exclusiveMinimum", gt)
	}
	if lt <= hi && lt < inf {
		out.Set("exclusiveMaximum", lt)
	}
	setMultiples(out, multiples)
}

func setMultiples(out *ordered.Object, multiples []any) {
	if len(multiples) == 1 {
		out.Set("multipleOf", multiples[0])
	} else if len(multiples) > 1 {
		all := make([]any, len(multiples))
		for i, m := range multiples {
			all[i] = object("multipleOf", m)
		}
		out.Set("allOf", all)
	}
}

// refinements lists custom rules by their messages, or as true if none of
// them has a fixed message.
func (c *JSONSchemas) refinements(out *ordered.Object, n *node, path string) {
	var texts []string
	found := false
	for _, ch := range n.checks {
		if ch.op != opRefine {
			continue
		}
		found = true
		if ch.msg.text != "" {
			texts = append(texts, ch.msg.text)
		}
	}
	if !found {
		return
	}
	c.limit("unrepresentable_refinement", path, "a custom rule cannot be expressed in JSON Schema")
	if len(texts) > 0 {
		out.Set("x-goflow-refinements", texts)
	} else {
		out.Set("x-goflow-refinements", true)
	}
}
