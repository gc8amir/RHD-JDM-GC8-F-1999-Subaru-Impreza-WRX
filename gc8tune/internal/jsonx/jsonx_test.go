package jsonx

import (
	"bytes"
	"strings"
	"testing"
)

const sample = "{\r\n \".cal_id\": \"AE481\",\r\n \".meta\": {\r\n  \"Author\": \"me\",\r\n  \"Comments\": \"a\\r\\r\\nb \\\"q\\\" \\\\ \\t\"\r\n },\r\n \"empty_a\": [],\r\n \"empty_o\": {},\r\n \"maps\": [\r\n  {\r\n   \"data\": [\r\n    \"1.0, 2.0\",\r\n    \"3.0, 4.0\"\r\n   ],\r\n   \"id\": \"x\",\r\n   \"units\": \"°BTDC λ N·m\"\r\n  }\r\n ],\r\n \"n\": -12.50e+3,\r\n \"t\": true,\r\n \"z\": null\r\n}"

func TestRoundTripExact(t *testing.T) {
	v, st, err := RoundTrips([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if st.Indent != 1 || st.Newline != "\r\n" || st.TrailingNewline {
		t.Fatalf("style = %+v", st)
	}
	if got := v.Get("n").Str; got != "-12.50e+3" {
		t.Fatalf("number literal changed: %q", got)
	}
	if got, _ := v.Get(".meta").Get("Comments").StringOf(); got != "a\r\r\nb \"q\" \\ \t" {
		t.Fatalf("string decoded wrong: %q", got)
	}
}

func TestStyles(t *testing.T) {
	for _, tc := range []struct{ name, text string }{
		{"lf-2", "{\n  \"a\": [\n    1,\n    2\n  ]\n}\n"},
		{"crlf-4-trailing", "{\r\n    \"a\": \"b\"\r\n}\r\n"},
		{"lf-1", "{\n \"a\": {\n  \"b\": false\n }\n}"},
	} {
		if _, _, err := RoundTrips([]byte(tc.text)); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

func TestLayoutErrorReportsOffset(t *testing.T) {
	// Valid JSON, but written compactly: must be refused, not silently reformatted.
	_, _, err := RoundTrips([]byte("{\n \"a\": [1, 2]\n}"))
	le, ok := err.(*LayoutError)
	if !ok {
		t.Fatalf("want LayoutError, got %v", err)
	}
	if le.Offset != 9 {
		t.Fatalf("offset = %d", le.Offset)
	}
}

func TestParseRejects(t *testing.T) {
	bad := map[string]string{
		"trailing data":     "{}\n{}",
		"duplicate key":     "{\"a\": 1, \"a\": 2}",
		"leading zero":      "[01]",
		"bare control char": "[\"a\tb\"]",
		"bad escape":        "[\"\\x\"]",
		"unpaired high":     "[\"\\ud800\"]",
		"unpaired low":      "[\"\\udc00\"]",
		"truncated":         "{\"a\": ",
		"single quote":      "['a']",
		"trailing comma":    "[1,]",
		"nan":               "[NaN]",
		"bom":               "\xef\xbb\xbf{}",
		"invalid utf8":      "[\"\xff\"]",
		"deep":              strings.Repeat("[", 100) + strings.Repeat("]", 100),
	}
	for name, text := range bad {
		if _, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s: accepted %q", name, text)
		}
	}
}

func TestEscapes(t *testing.T) {
	v, err := Parse([]byte(`["\u00e9\ud83d\ude00\/\b\f\u0001"]`))
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Arr[0].Str; got != "é😀/\b\f\x01" {
		t.Fatalf("decoded %q", got)
	}
	out := v.Encode(Style{Indent: 1, Newline: "\n"})
	want := "[\n \"é😀/\\b\\f\\u0001\"\n]"
	if !bytes.Equal(out, []byte(want)) {
		t.Fatalf("encoded %q want %q", out, want)
	}
}

func TestSetAndGet(t *testing.T) {
	v, _ := Parse([]byte(`{"a": "1"}`))
	v.Set("a", NewString("2"))
	v.Set("b", NewString("3"))
	if s, _ := v.Get("a").StringOf(); s != "2" {
		t.Fatal(s)
	}
	if len(v.Obj) != 2 || v.Obj[1].Key != "b" {
		t.Fatalf("%+v", v.Obj)
	}
	if v.Get("missing") != nil || (*Value)(nil).Get("x") != nil {
		t.Fatal("Get on missing/nil must be nil")
	}
}
