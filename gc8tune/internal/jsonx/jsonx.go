// Package jsonx is a small JSON document model that preserves everything a
// text-exact round trip needs: member order, the literal text of numbers, and
// the layout conventions of the writer that produced the file.
//
// The projectLAMBDA .tune files this tool reads are JSON documents that the
// vendor application also re-reads. If a map in a tune cannot be read there,
// the application carries on with factory values for it (it has a message
// for that case), so this tool
// never "pretty prints" on its own terms: it re-emits a document in the exact
// layout it was read in, and callers verify that with RoundTrips before they
// are allowed to write.
package jsonx

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Kind identifies the type of a JSON value.
type Kind int

const (
	Null Kind = iota
	Bool
	Number
	String
	Array
	Object
)

func (k Kind) String() string {
	switch k {
	case Null:
		return "null"
	case Bool:
		return "bool"
	case Number:
		return "number"
	case String:
		return "string"
	case Array:
		return "array"
	case Object:
		return "object"
	}
	return "invalid"
}

// Member is one key/value pair of an object, in document order.
type Member struct {
	Key string
	Val *Value
}

// Value is a JSON value. Numbers keep their literal text in Str so that
// re-encoding never changes them.
type Value struct {
	Kind Kind
	Str  string // decoded text for String, literal text for Number
	Bool bool
	Arr  []*Value
	Obj  []Member
}

// NewString returns a string value.
func NewString(s string) *Value { return &Value{Kind: String, Str: s} }

// Get returns the member named key of an object, or nil.
func (v *Value) Get(key string) *Value {
	if v == nil || v.Kind != Object {
		return nil
	}
	for i := range v.Obj {
		if v.Obj[i].Key == key {
			return v.Obj[i].Val
		}
	}
	return nil
}

// Set replaces the member named key, or appends it when absent.
func (v *Value) Set(key string, val *Value) {
	for i := range v.Obj {
		if v.Obj[i].Key == key {
			v.Obj[i].Val = val
			return
		}
	}
	v.Obj = append(v.Obj, Member{Key: key, Val: val})
}

// StringOf returns the text of a String value and whether v is one.
func (v *Value) StringOf() (string, bool) {
	if v == nil || v.Kind != String {
		return "", false
	}
	return v.Str, true
}

// ---------------------------------------------------------------- parsing

// SyntaxError reports where parsing failed.
type SyntaxError struct {
	Offset int
	Msg    string
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf("json: %s at byte %d", e.Msg, e.Offset)
}

type parser struct {
	b     []byte
	i     int
	depth int
}

const maxDepth = 64

// Parse decodes a complete JSON document. It is strict: no trailing data, no
// duplicate object keys, no invalid UTF-8, no control characters in strings.
func Parse(data []byte) (*Value, error) {
	if bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		return nil, &SyntaxError{0, "unexpected UTF-8 byte order mark"}
	}
	if !utf8.Valid(data) {
		return nil, &SyntaxError{0, "document is not valid UTF-8"}
	}
	p := &parser{b: data}
	p.ws()
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	p.ws()
	if p.i != len(p.b) {
		return nil, p.errf("unexpected data after the document")
	}
	return v, nil
}

func (p *parser) errf(format string, a ...any) error {
	return &SyntaxError{p.i, fmt.Sprintf(format, a...)}
}

func (p *parser) ws() {
	for p.i < len(p.b) {
		switch p.b[p.i] {
		case ' ', '\t', '\r', '\n':
			p.i++
		default:
			return
		}
	}
}

func (p *parser) value() (*Value, error) {
	if p.i >= len(p.b) {
		return nil, p.errf("unexpected end of document")
	}
	switch c := p.b[p.i]; {
	case c == '{':
		return p.object()
	case c == '[':
		return p.array()
	case c == '"':
		s, err := p.str()
		if err != nil {
			return nil, err
		}
		return &Value{Kind: String, Str: s}, nil
	case c == 't':
		return p.lit("true", &Value{Kind: Bool, Bool: true})
	case c == 'f':
		return p.lit("false", &Value{Kind: Bool})
	case c == 'n':
		return p.lit("null", &Value{Kind: Null})
	case c == '-' || (c >= '0' && c <= '9'):
		return p.number()
	}
	return nil, p.errf("unexpected character %q", p.b[p.i])
}

func (p *parser) lit(word string, v *Value) (*Value, error) {
	if !bytes.HasPrefix(p.b[p.i:], []byte(word)) {
		return nil, p.errf("invalid literal")
	}
	p.i += len(word)
	return v, nil
}

func (p *parser) number() (*Value, error) {
	start := p.i
	if p.b[p.i] == '-' {
		p.i++
	}
	digits := func() int {
		n := 0
		for p.i < len(p.b) && p.b[p.i] >= '0' && p.b[p.i] <= '9' {
			p.i++
			n++
		}
		return n
	}
	intStart := p.i
	if digits() == 0 {
		return nil, p.errf("invalid number")
	}
	if p.b[intStart] == '0' && p.i-intStart > 1 {
		p.i = intStart
		return nil, p.errf("number has a leading zero")
	}
	if p.i < len(p.b) && p.b[p.i] == '.' {
		p.i++
		if digits() == 0 {
			return nil, p.errf("invalid number fraction")
		}
	}
	if p.i < len(p.b) && (p.b[p.i] == 'e' || p.b[p.i] == 'E') {
		p.i++
		if p.i < len(p.b) && (p.b[p.i] == '+' || p.b[p.i] == '-') {
			p.i++
		}
		if digits() == 0 {
			return nil, p.errf("invalid number exponent")
		}
	}
	return &Value{Kind: Number, Str: string(p.b[start:p.i])}, nil
}

func (p *parser) str() (string, error) {
	p.i++ // opening quote
	var sb strings.Builder
	for {
		if p.i >= len(p.b) {
			return "", p.errf("unterminated string")
		}
		c := p.b[p.i]
		switch {
		case c == '"':
			p.i++
			return sb.String(), nil
		case c < 0x20:
			return "", p.errf("unescaped control character in string")
		case c == '\\':
			p.i++
			if p.i >= len(p.b) {
				return "", p.errf("unterminated escape")
			}
			switch e := p.b[p.i]; e {
			case '"', '\\', '/':
				sb.WriteByte(e)
			case 'b':
				sb.WriteByte('\b')
			case 'f':
				sb.WriteByte('\f')
			case 'n':
				sb.WriteByte('\n')
			case 'r':
				sb.WriteByte('\r')
			case 't':
				sb.WriteByte('\t')
			case 'u':
				r, err := p.hex4()
				if err != nil {
					return "", err
				}
				if r >= 0xD800 && r <= 0xDBFF { // high surrogate: need a low one
					if p.i+2 < len(p.b) && p.b[p.i+1] == '\\' && p.b[p.i+2] == 'u' {
						p.i += 2
						lo, err := p.hex4()
						if err != nil {
							return "", err
						}
						if lo < 0xDC00 || lo > 0xDFFF {
							return "", p.errf("invalid surrogate pair")
						}
						r = 0x10000 + (r-0xD800)<<10 + (lo - 0xDC00)
					} else {
						return "", p.errf("unpaired surrogate")
					}
				} else if r >= 0xDC00 && r <= 0xDFFF {
					return "", p.errf("unpaired surrogate")
				}
				sb.WriteRune(r)
			default:
				return "", p.errf("invalid escape \\%c", e)
			}
			p.i++
		default:
			sb.WriteByte(c)
			p.i++
		}
	}
}

// hex4 reads the four hex digits after "\u"; p.i is left on the last digit.
func (p *parser) hex4() (rune, error) {
	if p.i+4 >= len(p.b) {
		return 0, p.errf("truncated \\u escape")
	}
	var r rune
	for k := 1; k <= 4; k++ {
		c := p.b[p.i+k]
		switch {
		case c >= '0' && c <= '9':
			r = r<<4 | rune(c-'0')
		case c >= 'a' && c <= 'f':
			r = r<<4 | rune(c-'a'+10)
		case c >= 'A' && c <= 'F':
			r = r<<4 | rune(c-'A'+10)
		default:
			return 0, p.errf("invalid \\u escape")
		}
	}
	p.i += 4
	return r, nil
}

func (p *parser) enter() error {
	p.depth++
	if p.depth > maxDepth {
		return p.errf("document is nested too deeply")
	}
	return nil
}

func (p *parser) array() (*Value, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer func() { p.depth-- }()
	p.i++
	v := &Value{Kind: Array, Arr: []*Value{}}
	p.ws()
	if p.i < len(p.b) && p.b[p.i] == ']' {
		p.i++
		return v, nil
	}
	for {
		p.ws()
		e, err := p.value()
		if err != nil {
			return nil, err
		}
		v.Arr = append(v.Arr, e)
		p.ws()
		if p.i >= len(p.b) {
			return nil, p.errf("unterminated array")
		}
		if p.b[p.i] == ',' {
			p.i++
			continue
		}
		if p.b[p.i] == ']' {
			p.i++
			return v, nil
		}
		return nil, p.errf("expected ',' or ']'")
	}
}

func (p *parser) object() (*Value, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer func() { p.depth-- }()
	p.i++
	v := &Value{Kind: Object, Obj: []Member{}}
	p.ws()
	if p.i < len(p.b) && p.b[p.i] == '}' {
		p.i++
		return v, nil
	}
	seen := map[string]bool{}
	for {
		p.ws()
		if p.i >= len(p.b) || p.b[p.i] != '"' {
			return nil, p.errf("expected an object key")
		}
		keyAt := p.i
		k, err := p.str()
		if err != nil {
			return nil, err
		}
		if seen[k] {
			return nil, &SyntaxError{keyAt, fmt.Sprintf("duplicate object key %q", k)}
		}
		seen[k] = true
		p.ws()
		if p.i >= len(p.b) || p.b[p.i] != ':' {
			return nil, p.errf("expected ':'")
		}
		p.i++
		p.ws()
		val, err := p.value()
		if err != nil {
			return nil, err
		}
		v.Obj = append(v.Obj, Member{Key: k, Val: val})
		p.ws()
		if p.i >= len(p.b) {
			return nil, p.errf("unterminated object")
		}
		if p.b[p.i] == ',' {
			p.i++
			continue
		}
		if p.b[p.i] == '}' {
			p.i++
			return v, nil
		}
		return nil, p.errf("expected ',' or '}'")
	}
}

// --------------------------------------------------------------- encoding

// Style is the layout of a JSON text: how deep each level is indented, which
// line terminator is used, and whether the text ends with one.
type Style struct {
	Indent          int    // spaces per nesting level
	Newline         string // "\r\n" or "\n"
	TrailingNewline bool
}

// DefaultStyle is the layout the vendor application writes: one space per
// level, CRLF line endings, no terminator after the closing brace.
var DefaultStyle = Style{Indent: 1, Newline: "\r\n"}

// DetectStyle infers the layout of an existing document.
func DetectStyle(data []byte) (Style, error) {
	st := Style{Newline: "\n"}
	nl := bytes.IndexByte(data, '\n')
	if nl < 0 {
		return st, errors.New("json: single-line documents are not supported")
	}
	if nl > 0 && data[nl-1] == '\r' {
		st.Newline = "\r\n"
	}
	// Indentation of the first nested line.
	i := nl + 1
	for i < len(data) && data[i] == ' ' {
		i++
	}
	st.Indent = i - (nl + 1)
	if st.Indent < 1 {
		return st, errors.New("json: could not determine indentation")
	}
	st.TrailingNewline = bytes.HasSuffix(data, []byte("\n"))
	return st, nil
}

// Encode renders v in the given style. The layout matches what the vendor
// application writes: every object member and array element on its own line,
// "key": value with one space after the colon, empty containers as {} and [],
// strings with only the mandatory escapes, and non-ASCII text as raw UTF-8.
func (v *Value) Encode(st Style) []byte {
	var b bytes.Buffer
	v.enc(&b, st, 0)
	if st.TrailingNewline {
		b.WriteString(st.Newline)
	}
	return b.Bytes()
}

func pad(b *bytes.Buffer, n int) {
	for ; n > 0; n-- {
		b.WriteByte(' ')
	}
}

func (v *Value) enc(b *bytes.Buffer, st Style, level int) {
	switch v.Kind {
	case Null:
		b.WriteString("null")
	case Bool:
		if v.Bool {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case Number:
		b.WriteString(v.Str)
	case String:
		encString(b, v.Str)
	case Array:
		if len(v.Arr) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteByte('[')
		for i, e := range v.Arr {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(st.Newline)
			pad(b, (level+1)*st.Indent)
			e.enc(b, st, level+1)
		}
		b.WriteString(st.Newline)
		pad(b, level*st.Indent)
		b.WriteByte(']')
	case Object:
		if len(v.Obj) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteByte('{')
		for i, m := range v.Obj {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(st.Newline)
			pad(b, (level+1)*st.Indent)
			encString(b, m.Key)
			b.WriteString(": ")
			m.Val.enc(b, st, level+1)
		}
		b.WriteString(st.Newline)
		pad(b, level*st.Indent)
		b.WriteByte('}')
	}
}

const hexDigits = "0123456789abcdef"

func encString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"':
			b.WriteString(`\"`)
		case c == '\\':
			b.WriteString(`\\`)
		case c == '\b':
			b.WriteString(`\b`)
		case c == '\f':
			b.WriteString(`\f`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\t':
			b.WriteString(`\t`)
		case c < 0x20:
			b.WriteString(`\u00`)
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0xF])
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
}

// RoundTrips reports whether parsing data and encoding it again in its own
// detected style reproduces data exactly. Only documents for which this holds
// can be edited without disturbing bytes the edit did not intend to touch.
func RoundTrips(data []byte) (*Value, Style, error) {
	st, err := DetectStyle(data)
	if err != nil {
		return nil, st, err
	}
	v, err := Parse(data)
	if err != nil {
		return nil, st, err
	}
	out := v.Encode(st)
	if !bytes.Equal(out, data) {
		n := len(out)
		if len(data) < n {
			n = len(data)
		}
		at := n
		for i := 0; i < n; i++ {
			if out[i] != data[i] {
				at = i
				break
			}
		}
		return v, st, &LayoutError{Offset: at}
	}
	return v, st, nil
}

// LayoutError means a document parsed correctly but is not laid out the way
// this package writes, so it cannot be rewritten byte for byte.
type LayoutError struct{ Offset int }

func (e *LayoutError) Error() string {
	return fmt.Sprintf("json: document layout differs from the canonical tune layout at byte %d", e.Offset)
}
