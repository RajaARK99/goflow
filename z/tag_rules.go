package z

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var (
	errTagRule  = errors.New("there is no such rule for this type")
	errTagFirst = errors.New("must be the first rule")
	errTagArg   = errors.New("needs a value")
	errTagNoArg = errors.New("takes no value")
	errTagMsg   = errors.New("takes no message")
)

func (r tagRule) apply(n *node, first bool) (*node, error) {
	common := wrapAny(n)
	plain := !r.hasArg && r.msg == nil
	switch r.name {
	case "":
		if !first {
			return nil, errors.New("a message without a rule is about the type, and must be first")
		}
		return common.with(func(n *node) { n.msg = text(r.msg) }).n, nil
	case "optional", "nullable", "nullish":
		if !plain {
			return nil, errors.New("takes no value or message")
		}
		return map[string]func() *AnySchema{"optional": common.Optional, "nullable": common.Nullable, "nullish": common.Nullish}[r.name]().n, nil
	case "describe":
		if !r.hasArg {
			return nil, errTagArg
		}
		return common.Describe(r.arg).n, nil
	case "default":
		if !r.hasArg {
			return nil, errTagArg
		}
		if r.msg != nil {
			return nil, errTagMsg
		}
		v, err := tagValue(n, r.arg)
		if err != nil {
			return nil, err
		}
		return common.setDefault(v).n, nil
	case "enum", "literal":
		if !first {
			return nil, errTagFirst
		}
		if !r.hasArg {
			return nil, errTagArg
		}
		list := []string{r.arg}
		if r.name == "enum" {
			list = strings.Split(r.arg, "|")
		}
		out := &node{kind: kindEnum, msg: text(r.msg)}
		for _, s := range list {
			v, err := tagValue(n, s)
			if err != nil {
				return nil, err
			}
			out.values = append(out.values, v)
		}
		return out, nil
	}
	if format := tagFormats[r.name]; format != nil && n.kind == kindString {
		if !first {
			return nil, errTagFirst
		}
		if r.hasArg {
			return nil, errTagNoArg
		}
		return format(r.msg...).n, nil
	}

	var out *node
	err := errTagRule
	switch n.kind {
	case kindString:
		out, err = tagText[r.name].apply(r, wrapString(n))
	case kindInt:
		out, err = tagInt[r.name].apply(r, wrapInt(n))
	case kindNumber:
		out, err = tagNumber[r.name].apply(r, wrapNumber(n))
	case kindArray:
		out, err = tagArray[r.name].apply(r, wrapArray(n))
	}
	return out, err
}

// tagValue reads a value of the type of n.
func tagValue(n *node, s string) (any, error) {
	var v any
	var err error
	switch n.kind {
	case kindString:
		return s, nil
	case kindInt:
		v, err = strconv.ParseInt(s, decimal, bits64)
	case kindNumber:
		v, err = strconv.ParseFloat(s, bits64)
	case kindBool:
		v, err = strconv.ParseBool(s)
	case kindEnum:
		switch n.values[0].(type) {
		case string:
			return s, nil
		case int64:
			v, err = strconv.ParseInt(s, decimal, bits64)
		case float64:
			v, err = strconv.ParseFloat(s, bits64)
		default:
			v, err = strconv.ParseBool(s)
		}
	default:
		return nil, errTagRule
	}
	if err != nil {
		return nil, fmt.Errorf("%q is not a value of this type", s)
	}
	return v, nil
}

var tagFormats = map[string]func(...string) *StringSchema{
	"email": Email, "uuid": UUID, "url": URL, "isoDate": ISODate, "isoTime": ISOTime, "isoDateTime": ISODateTime,
	"isoDateTimeOffset": ISODateTimeOffset, "ipv4": IPv4, "ipv6": IPv6, "base64": Base64,
}

// tagMethod calls a method of the schema S. Exactly one function is set.
type tagMethod[S any] struct {
	none func(*S, ...string) *S
	num  func(*S, float64, ...string) *S
	int  func(*S, int64, ...string) *S
	len  func(*S, int, ...string) *S
	text func(*S, string, ...string) *S
	bare func(*S) *S
}

func (m tagMethod[S]) apply(r tagRule, s *S) (*node, error) {
	takesArg := m.num != nil || m.int != nil || m.len != nil || m.text != nil
	switch {
	case !takesArg && m.none == nil && m.bare == nil:
		return nil, errTagRule
	case takesArg && !r.hasArg:
		return nil, errTagArg
	case !takesArg && r.hasArg:
		return nil, errTagNoArg
	case m.bare != nil && r.msg != nil:
		return nil, errTagMsg
	}
	bad := fmt.Errorf("%q is not a number that fits", r.arg)
	switch {
	case m.num != nil:
		v, err := strconv.ParseFloat(r.arg, bits64)
		if err != nil {
			return nil, bad
		}
		s = m.num(s, v, r.msg...)
	case m.int != nil:
		v, err := strconv.ParseInt(r.arg, decimal, bits64)
		if err != nil {
			return nil, bad
		}
		s = m.int(s, v, r.msg...)
	case m.len != nil:
		v, err := strconv.ParseInt(r.arg, decimal, lengthBits)
		if err != nil {
			return nil, bad
		}
		s = m.len(s, int(v), r.msg...)
	case m.text != nil:
		s = m.text(s, r.arg, r.msg...)
	case m.none != nil:
		s = m.none(s, r.msg...)
	default:
		s = m.bare(s)
	}
	return any(s).(Schema).schema(), nil
}

var (
	tagText = map[string]tagMethod[StringSchema]{
		"min": {len: (*StringSchema).Min}, "max": {len: (*StringSchema).Max}, "length": {len: (*StringSchema).Length},
		"nonempty": {none: (*StringSchema).Nonempty}, "regex": {text: (*StringSchema).Regex},
		"startsWith": {text: (*StringSchema).StartsWith}, "endsWith": {text: (*StringSchema).EndsWith}, "includes": {text: (*StringSchema).Includes},
		"trim": {bare: (*StringSchema).Trim}, "toLowerCase": {bare: (*StringSchema).ToLowerCase}, "toUpperCase": {bare: (*StringSchema).ToUpperCase},
	}
	tagInt = map[string]tagMethod[IntSchema]{
		"min": {int: (*IntSchema).Min}, "max": {int: (*IntSchema).Max}, "gt": {int: (*IntSchema).Gt}, "lt": {int: (*IntSchema).Lt},
		"positive": {none: (*IntSchema).Positive}, "negative": {none: (*IntSchema).Negative},
		"nonnegative": {none: (*IntSchema).Nonnegative}, "nonpositive": {none: (*IntSchema).Nonpositive}, "multipleOf": {int: (*IntSchema).MultipleOf},
	}
	tagNumber = map[string]tagMethod[NumberSchema]{
		"min": {num: (*NumberSchema).Min}, "max": {num: (*NumberSchema).Max}, "gt": {num: (*NumberSchema).Gt}, "lt": {num: (*NumberSchema).Lt},
		"positive": {none: (*NumberSchema).Positive}, "negative": {none: (*NumberSchema).Negative},
		"nonnegative": {none: (*NumberSchema).Nonnegative}, "nonpositive": {none: (*NumberSchema).Nonpositive}, "multipleOf": {num: (*NumberSchema).MultipleOf},
	}
	tagArray = map[string]tagMethod[ArraySchema]{
		"min": {len: (*ArraySchema).Min}, "max": {len: (*ArraySchema).Max}, "length": {len: (*ArraySchema).Length}, "nonempty": {none: (*ArraySchema).Nonempty},
	}
)
