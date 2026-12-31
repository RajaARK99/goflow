package z

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Code says what kind of problem an [Issue] is. The values are those of Zod.
type Code string

// The codes of issues.
const (
	// InvalidType means that a value has the wrong type or is absent.
	InvalidType Code = "invalid_type"
	// InvalidValue means that a value is not one of those that are listed.
	InvalidValue Code = "invalid_value"
	// InvalidFormat means that text does not have the form it should have.
	InvalidFormat Code = "invalid_format"
	// InvalidKey means that a key of a record does not satisfy its schema.
	InvalidKey Code = "invalid_key"
	// TooSmall means that a number, length, or size is below the smallest.
	TooSmall Code = "too_small"
	// TooBig means that a number, length, or size is above the largest.
	TooBig Code = "too_big"
	// NotMultipleOf means that a number is not a multiple of another.
	NotMultipleOf Code = "not_multiple_of"
	// UnrecognizedKeys means that an object has fields it should not have.
	UnrecognizedKeys Code = "unrecognized_keys"
	// InvalidUnion means that a value fits no variant of a union.
	InvalidUnion Code = "invalid_union"
	// Custom means that a refinement or transform refused a value.
	Custom Code = "custom"
)

// Issue is one problem with the data. Which fields are set depends on Code.
// Its JSON form is that of Zod.
type Issue struct {
	Code    Code
	Path    []any // field names (string) and array indexes (int)
	Message string
	In      string // where the value came from, if WithTextFields is used

	Expected         string         // InvalidType
	Origin           string         // TooSmall, TooBig: "string", "number", "int", or "array"
	Minimum, Maximum any            // TooSmall, TooBig: int, int64, or float64
	Inclusive, Exact bool           // TooSmall, TooBig
	Format           string         // InvalidFormat
	Pattern          string         // InvalidFormat, for Regex
	Prefix           string         // InvalidFormat, for StartsWith
	Suffix           string         // InvalidFormat, for EndsWith
	Includes         string         // InvalidFormat, for Includes
	Divisor          any            // NotMultipleOf: int64 or float64
	Values           []any          // InvalidValue
	Keys             []string       // UnrecognizedKeys
	Issues           []Issue        // InvalidKey: what is wrong with the key
	Errors           [][]Issue      // InvalidUnion: what is wrong for each variant
	Discriminator    string         // InvalidUnion: the field that tells variants apart
	Options          []any          // InvalidUnion: the values of that field
	Params           map[string]any // Custom

	// Input is the rejected value if it is text, a number, or a boolean. It
	// is meant for message functions and is never part of the JSON form.
	Input any
	// Missing reports that the value was absent.
	Missing bool

	received string
}

// MarshalJSON encodes the issue like Zod, without the input.
func (i Issue) MarshalJSON() ([]byte, error) {
	out := struct {
		Code          Code           `json:"code"`
		Path          []any          `json:"path"`
		Message       string         `json:"message"`
		In            string         `json:"in,omitempty"`
		Expected      string         `json:"expected,omitempty"`
		Origin        string         `json:"origin,omitempty"`
		Minimum       any            `json:"minimum,omitempty"`
		Maximum       any            `json:"maximum,omitempty"`
		Inclusive     *bool          `json:"inclusive,omitempty"`
		Exact         bool           `json:"exact,omitempty"`
		Format        string         `json:"format,omitempty"`
		Pattern       string         `json:"pattern,omitempty"`
		Prefix        string         `json:"prefix,omitempty"`
		Suffix        string         `json:"suffix,omitempty"`
		Includes      string         `json:"includes,omitempty"`
		Divisor       any            `json:"divisor,omitempty"`
		Values        []any          `json:"values,omitempty"`
		Keys          []string       `json:"keys,omitempty"`
		Issues        []Issue        `json:"issues,omitempty"`
		Errors        *[][]Issue     `json:"errors,omitempty"`
		Discriminator string         `json:"discriminator,omitempty"`
		Options       []any          `json:"options,omitempty"`
		Params        map[string]any `json:"params,omitempty"`
	}{
		i.Code, i.Path, i.Message, i.In, i.Expected, i.Origin, i.Minimum, i.Maximum, nil, i.Exact, i.Format,
		i.Pattern, i.Prefix, i.Suffix, i.Includes, i.Divisor, i.Values, i.Keys, i.Issues, nil, i.Discriminator, i.Options, i.Params,
	}
	if i.Code == InvalidUnion {
		if i.Errors == nil {
			i.Errors = [][]Issue{}
		}
		out.Errors = &i.Errors
	}
	if out.Path == nil {
		out.Path = []any{}
	}
	if i.Code == TooSmall || i.Code == TooBig {
		out.Inclusive = &i.Inclusive
	}
	return json.Marshal(out)
}

// defaultMessage returns Zod's English text.
func defaultMessage(i *Issue) string {
	bound := func(adjective, sign string, limit any) string {
		if i.Inclusive {
			sign += "="
		}
		if i.Exact {
			sign = "exactly "
		}
		switch i.Origin {
		case "string":
			return fmt.Sprintf("Too %s: expected string to have %s%s characters", adjective, sign, display(limit))
		case "file":
			return fmt.Sprintf("Too %s: expected file to have %s%s bytes", adjective, sign, display(limit))
		case "array":
			return fmt.Sprintf("Too %s: expected array to have %s%s items", adjective, sign, display(limit))
		}
		return fmt.Sprintf("Too %s: expected %s to be %s%s", adjective, i.Origin, sign, display(limit))
	}
	switch i.Code {
	case InvalidType:
		return "Invalid input: expected " + i.Expected + ", received " + i.received
	case InvalidValue:
		vs := make([]string, len(i.Values))
		for k, v := range i.Values {
			vs[k] = display(v)
		}
		if len(vs) == 1 {
			return "Invalid input: expected " + vs[0]
		}
		return "Invalid option: expected one of " + strings.Join(vs, "|")
	case TooSmall:
		return bound("small", ">", i.Minimum)
	case TooBig:
		return bound("big", "<", i.Maximum)
	case NotMultipleOf:
		return "Invalid number: must be a multiple of " + display(i.Divisor)
	case UnrecognizedKeys:
		s := "Unrecognized key"
		if len(i.Keys) > 1 {
			s += "s"
		}
		return s + `: "` + strings.Join(i.Keys, `", "`) + `"`
	case InvalidKey:
		return "Invalid key in record"
	case InvalidUnion:
		if i.Discriminator != "" {
			options := make([]string, len(i.Options))
			for k, v := range i.Options {
				options[k] = fmt.Sprintf("'%v'", v)
			}
			return "Invalid discriminator value. Expected " + strings.Join(options, " | ")
		}
	case InvalidFormat:
		switch i.Format {
		case "starts_with":
			return `Invalid string: must start with "` + i.Prefix + `"`
		case "ends_with":
			return `Invalid string: must end with "` + i.Suffix + `"`
		case "includes":
			return `Invalid string: must include "` + i.Includes + `"`
		case "regex":
			return "Invalid string: must match pattern " + i.Pattern
		}
		return "Invalid " + formatNames[i.Format]
	}
	return "Invalid input"
}

var formatNames = map[string]string{
	"email": "email address", "uuid": "UUID", "url": "URL", "date": "ISO date", "time": "ISO time",
	"datetime": "ISO datetime", "ipv4": "IPv4 address", "ipv6": "IPv6 address", "base64": "base64-encoded string",
	"utf8": "UTF-8 text",
}

func display(v any) string {
	switch v := v.(type) {
	case string:
		return `"` + v + `"`
	case float64:
		return strconv.FormatFloat(v, 'f', -1, bits64)
	}
	return fmt.Sprint(v)
}

// Error is returned by Parse and Validate when the data does not satisfy the
// schema.
type Error struct {
	Issues []Issue
}

// Error lists the issues on one line. It does not contain the input.
func (e *Error) Error() string {
	parts := make([]string, len(e.Issues))
	for i, iss := range e.Issues {
		if p := pathString(iss.Path); p != "" {
			parts[i] = "at " + p + ": " + iss.Message
		} else {
			parts[i] = iss.Message
		}
	}
	return strings.Join(parts, "; ")
}

// Pretty formats the issues for people, like z.prettifyError.
func (e *Error) Pretty() string {
	sorted := slices.Clone(e.Issues)
	slices.SortStableFunc(sorted, func(a, b Issue) int { return len(a.Path) - len(b.Path) })
	var lines []string
	for _, iss := range sorted {
		lines = append(lines, "✖ "+iss.Message)
		if len(iss.Path) > 0 {
			lines = append(lines, "  → at "+pathString(iss.Path))
		}
	}
	return strings.Join(lines, "\n")
}

// Flat groups messages by top-level field.
type Flat struct {
	FormErrors  []string            `json:"formErrors"`
	FieldErrors map[string][]string `json:"fieldErrors"`
}

// Flatten groups the messages like z.flattenError, which suits forms.
func (e *Error) Flatten() Flat {
	f := Flat{FormErrors: []string{}, FieldErrors: map[string][]string{}}
	for _, iss := range e.Issues {
		if len(iss.Path) == 0 {
			f.FormErrors = append(f.FormErrors, iss.Message)
			continue
		}
		name := fmt.Sprint(iss.Path[0])
		f.FieldErrors[name] = append(f.FieldErrors[name], iss.Message)
	}
	return f
}

var identifier = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

func pathString(path []any) string {
	var b strings.Builder
	for _, p := range path {
		s, isName := p.(string)
		switch {
		case !isName:
			fmt.Fprintf(&b, "[%v]", p)
		case identifier.MatchString(s):
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			b.WriteString(s)
		default:
			b.WriteString("[" + strconv.Quote(s) + "]")
		}
	}
	return b.String()
}
