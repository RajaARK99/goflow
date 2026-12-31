package z

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"io"
	"math"
	"unicode/utf8"
)

// scanner splits JSON text into the pieces that the walk needs. It does only
// that, which makes it faster than jsontext.Decoder, but it must accept and
// refuse exactly the same text: FuzzSyntax compares the two. Values that no
// schema looks into are left to jsontext.
type scanner struct {
	data []byte
	pos  int
	// trusted text comes from the encoder and is known to be valid.
	trusted bool
}

// errSyntax stops the walk. syntaxError finds out what is wrong.
var errSyntax = errors.New("syntax error")

// syntaxError describes the first error of data in the words of jsontext.
func syntaxError(data []byte) error {
	d := jsontext.NewDecoder(bytes.NewReader(data))
	if _, err := d.ReadValue(); err == io.EOF {
		return io.ErrUnexpectedEOF
	} else if err != nil {
		return err
	}
	if _, err := d.ReadToken(); err != nil && err != io.EOF {
		return err
	}
	return errors.New("unexpected data after the value")
}

func (s *scanner) space() {
	for s.pos < len(s.data) {
		switch s.data[s.pos] {
		case ' ', '\n', '\r', '\t':
			s.pos++
		default:
			return
		}
	}
}

// kind returns the first byte of the next value, with '0' for all numbers. It
// returns 0 if no value can start there.
func (s *scanner) kind() byte {
	s.space()
	if s.pos == len(s.data) {
		return 0
	}
	switch c := s.data[s.pos]; c {
	case '"', '{', '[', 'n', 't', 'f':
		return c
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return '0'
	}
	return 0
}

// open consumes the bracket that kind found.
func (s *scanner) open() { s.pos++ }

// more prepares for the next element of an array or object, or consumes its
// end and returns false.
func (s *scanner) more(end byte, first bool) (bool, error) {
	s.space()
	if s.pos == len(s.data) {
		return false, errSyntax
	}
	if s.data[s.pos] == end {
		s.pos++
		return false, nil
	}
	if first {
		return true, nil
	}
	if s.data[s.pos] != ',' {
		return false, errSyntax
	}
	s.pos++
	s.space() // the end cannot follow, because no value starts with it
	return true, nil
}

// take consumes label, a quoted name with its colon, if it comes next in just
// this spelling.
func (s *scanner) take(label []byte) bool {
	s.space()
	if !bytes.HasPrefix(s.data[s.pos:], label) {
		return false
	}
	s.pos += len(label)
	return true
}

// name reads an object key, with its quotes, and the colon.
func (s *scanner) name() ([]byte, error) {
	s.space()
	if s.pos == len(s.data) || s.data[s.pos] != '"' {
		return nil, errSyntax
	}
	raw, err := s.text()
	if err != nil {
		return nil, err
	}
	s.space()
	if s.pos == len(s.data) || s.data[s.pos] != ':' {
		return nil, errSyntax
	}
	s.pos++
	return raw, nil
}

// scalar reads the text, number, or literal that kind found.
func (s *scanner) scalar(kind byte) ([]byte, error) {
	switch kind {
	case '"':
		return s.text()
	case '0':
		return s.number()
	case 'n':
		return s.literal("null")
	case 't':
		return s.literal("true")
	case 'f':
		return s.literal("false")
	}
	return nil, errSyntax
}

func (s *scanner) literal(want string) ([]byte, error) {
	end := s.pos + len(want)
	if end > len(s.data) || string(s.data[s.pos:end]) != want {
		return nil, errSyntax
	}
	raw := s.data[s.pos:end]
	s.pos = end
	return raw, nil // a wrong continuation is not a separator, so it is found next
}

// plain marks the bytes that need no attention inside text.
var plain = func() (t [math.MaxUint8 + 1]bool) {
	for c := ' '; c < utf8.RuneSelf; c++ {
		t[c] = c != '"' && c != '\\'
	}
	return t
}()

// text reads a string with its quotes.
func (s *scanner) text() ([]byte, error) {
	start := s.pos
	escaped, ascii := false, true
	for i := start + 1; i < len(s.data); i++ {
		if plain[s.data[i]] {
			continue
		}
		switch c := s.data[i]; {
		case c == '"':
			raw := s.data[start : i+1]
			s.pos = i + 1
			if s.trusted {
				return raw, nil
			}
			if escaped {
				if _, err := jsontext.AppendUnquote(nil, raw); err != nil {
					return nil, errSyntax
				}
			}
			if !ascii && !utf8.Valid(raw) {
				return nil, errSyntax
			}
			return raw, nil
		case c == '\\':
			escaped = true
			i++ // the escaped character cannot end the text
		case c < ' ':
			return nil, errSyntax
		case c >= utf8.RuneSelf:
			ascii = false
		}
	}
	return nil, errSyntax
}

func (s *scanner) number() ([]byte, error) {
	d, i := s.data, s.pos
	digits := func() bool {
		start := i
		for i < len(d) && isDigit(d[i]) {
			i++
		}
		return i > start
	}
	if d[i] == '-' {
		i++
	}
	if i < len(d) && d[i] == '0' {
		i++
	} else if !digits() {
		return nil, errSyntax
	}
	if i < len(d) && d[i] == '.' {
		i++
		if !digits() {
			return nil, errSyntax
		}
	}
	if i < len(d) && (d[i] == 'e' || d[i] == 'E') {
		i++
		if i < len(d) && (d[i] == '+' || d[i] == '-') {
			i++
		}
		if !digits() {
			return nil, errSyntax
		}
	}
	raw := d[s.pos:i]
	s.pos = i
	return raw, nil
}

// skip reads any value without looking into it.
func (s *scanner) skip() ([]byte, error) {
	k := s.kind()
	if k != '{' && k != '[' {
		return s.scalar(k)
	}
	start, depth := s.pos, 0
	for i := start; i < len(s.data); i++ {
		switch s.data[i] {
		case '"':
			for i++; i < len(s.data) && s.data[i] != '"'; i++ {
				if s.data[i] == '\\' {
					i++
				}
			}
		case '{', '[':
			depth++
		case '}', ']':
			if depth--; depth > 0 {
				continue
			}
			raw := s.data[start : i+1]
			s.pos = i + 1
			if !s.trusted && !jsontext.Value(raw).IsValid() {
				return nil, errSyntax
			}
			return raw, nil
		}
	}
	return nil, errSyntax
}

// end checks that nothing follows.
func (s *scanner) end() error {
	if s.space(); s.pos != len(s.data) {
		return errSyntax
	}
	return nil
}

// nameSet finds duplicate names.
type nameSet struct {
	list []string
	all  map[string]struct{}
}

// add reports whether name is new.
func (n *nameSet) add(name string) bool {
	if n.all != nil {
		if _, dup := n.all[name]; dup {
			return false
		}
		n.all[name] = struct{}{}
		return true
	}
	for _, s := range n.list {
		if s == name {
			return false
		}
	}
	n.list = append(n.list, name)
	if len(n.list) == listedNames {
		n.all = make(map[string]struct{}, 2*listedNames)
		for _, s := range n.list {
			n.all[s] = struct{}{}
		}
	}
	return true
}
