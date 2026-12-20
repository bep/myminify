package myminify_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/bep/myminify"
	qt "github.com/frankban/quicktest"
)

func TestJSONMinifier(t *testing.T) {
	c := qt.New(t)
	m, err := myminify.New(myminify.Options{})
	c.Assert(err, qt.IsNil)

	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "object with nested arrays and strings",
			in: `{
  "title": "Hello   World",
  "escaped": "a \"quoted\" \\\\ path\n",
  "nums": [ 1,  2.50,  1e10,  -0 ],
  "flags": { "ok": true, "bad": false, "empty": null }
}`,
			want: `{"title":"Hello   World","escaped":"a \"quoted\" \\\\ path\n","nums":[1,2.50,1e10,-0],"flags":{"ok":true,"bad":false,"empty":null}}`,
		},
		{
			name: "escaped quote right before closing quote",
			in:   `{ "a": "\\", "b": "x\"y" }`,
			want: `{"a":"\\","b":"x\"y"}`,
		},
		{
			name: "unicode and non-ascii spaces preserved in strings",
			in:   "{\n  \"s\": \"a\u00a0b 🚀\"\n}",
			want: "{\"s\":\"a\u00a0b 🚀\"}",
		},
		{
			name: "malformed unclosed string preserved verbatim",
			in:   `{ "a": "unclosed   `,
			want: `{"a":"unclosed   `,
		},
		{
			name: "malformed trailing backslash inside string",
			in:   `"abc\`,
			want: `"abc\`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := m.String("application/json", tc.in)
			c.Assert(err, qt.IsNil)
			c.Assert(got, qt.Equals, tc.want)

			// Verify parity with encoding/json.Compact for valid JSON.
			if json.Valid([]byte(tc.in)) {
				var std bytes.Buffer
				c.Assert(json.Compact(&std, []byte(tc.in)), qt.IsNil)
				c.Assert(got, qt.Equals, std.String())
			}

			// Verify idempotency.
			got2, err := m.String("application/json", got)
			c.Assert(err, qt.IsNil)
			c.Assert(got2, qt.Equals, got)
		})
	}

	// Verify +json media type fallback (e.g. JSON-LD, Web Manifest).
	out, err := m.String("application/ld+json", "{\n  \"@type\": \"Article\"\n}")
	c.Assert(err, qt.IsNil)
	c.Assert(out, qt.Equals, `{"@type":"Article"}`)
}

func FuzzJSONMinifier(f *testing.F) {
	seeds := []string{
		`{ "a": [1, 2, "x \" y \\" ], "b": true }`,
		`"unterminated \`,
		`   [   ]   `,
		`{"k":"v\n\t\r"}`,
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}

	m, err := myminify.New(myminify.Options{})
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		out1, err := m.Bytes("application/json", src)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		out2, err := m.Bytes("application/json", out1)
		if err != nil {
			t.Fatalf("unexpected error on second pass: %v", err)
		}
		if !bytes.Equal(out1, out2) {
			t.Fatalf("not idempotent:\nsrc:  %q\nout1: %q\nout2: %q", src, out1, out2)
		}
		if json.Valid(src) {
			var std bytes.Buffer
			if err := json.Compact(&std, src); err == nil && !bytes.Equal(out1, std.Bytes()) {
				t.Fatalf("differs from json.Compact:\nsrc:  %q\ngot:  %q\nwant: %q", src, out1, std.Bytes())
			}
		}
	})
}

func BenchmarkJSONMinifier(b *testing.B) {
	var sb strings.Builder
	sb.WriteString("{\n  \"items\": [\n")
	for i := range 200 {
		if i > 0 {
			sb.WriteString(",\n")
		}
		sb.WriteString(`    {
      "id": 12345,
      "title": "Building Fast Static Sites with \"Hugo\"",
      "url": "https://gohugo.io/posts/fast-sites/",
      "tags": [ "go", "hugo", "performance" ],
      "published": true
    }`)
	}
	sb.WriteString("\n  ]\n}\n")

	src := []byte(sb.String())
	m, err := myminify.New(myminify.Options{})
	if err != nil {
		b.Fatal(err)
	}
	dst := make([]byte, 0, len(src))

	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		var err error
		dst, err = m.Append("application/json", dst[:0], src)
		if err != nil {
			b.Fatal(err)
		}
	}
}
