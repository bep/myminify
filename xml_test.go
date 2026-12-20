package myminify_test

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bep/myminify"
	qt "github.com/frankban/quicktest"
)

func TestXMLEdgeCasesAndOptions(t *testing.T) {
	c := qt.New(t)
	m, err := myminify.New(myminify.Options{})
	c.Assert(err, qt.IsNil)

	// Malformed/truncated XML left verbatim.
	got, err := m.String("text/xml", `<root><!-- unclosed`)
	c.Assert(err, qt.IsNil)
	c.Assert(got, qt.Equals, `<root><!-- unclosed`)

	// +xml structured suffix fallback (e.g. RSS, Atom).
	got, err = m.String("application/rss+xml", "<rss>\n  <channel/>\n</rss>")
	c.Assert(err, qt.IsNil)
	c.Assert(got, qt.Equals, "<rss><channel/></rss>")

	// KeepComments option.
	mKeep, err := myminify.New(myminify.Options{
		XML: myminify.XMLOptions{KeepComments: true},
	})
	c.Assert(err, qt.IsNil)
	got, err = mKeep.String("text/xml", "<root>\n  <!-- keep -->\n  <a>1</a>\n</root>")
	c.Assert(err, qt.IsNil)
	c.Assert(got, qt.Equals, "<root><!-- keep --><a>1</a></root>")
}

func TestSVGDelegationCacheAndBreakoutGuard(t *testing.T) {
	c := qt.New(t)
	var svgCacheHits atomic.Int64

	m, err := myminify.New(myminify.Options{
		Formats: map[string]myminify.FormatConfig{
			"image/svg+xml": {
				Minifier: myminify.NewSVGMinifier(myminify.XMLOptions{}),
				Cache: myminify.CacheFunc(func(key uint64, create func() ([]byte, error)) ([]byte, error) {
					svgCacheHits.Add(1)
					return create()
				}),
			},
			"text/css": {
				Minifier: myminify.MinifierFunc(func(dst, src []byte) ([]byte, error) {
					return append(dst, bytes.TrimSpace(src)...), nil
				}),
			},
			"text/javascript": {
				Minifier: myminify.MinifierFunc(func(dst, src []byte) ([]byte, error) {
					out := bytes.ReplaceAll(bytes.TrimSpace(src), []byte("BAD_CDATA"), []byte("]]>"))
					return append(dst, out...), nil
				}),
			},
		},
	})
	c.Assert(err, qt.IsNil)

	in := `<svg><style>  .a { fill: red; }  </style><style><![CDATA[  .a > .b { fill: blue; }  ]]></style></svg>`
	want := `<svg><style>.a { fill: red; }</style><style><![CDATA[.a > .b { fill: blue; }]]></style></svg>`

	got, err := m.String("image/svg+xml", in)
	c.Assert(err, qt.IsNil)
	c.Assert(got, qt.Equals, want)
	c.Assert(isValidXML([]byte(got)), qt.IsTrue)
	c.Assert(svgCacheHits.Load(), qt.Equals, int64(1))

	// CDATA breakout guard: if plugin produces "]]>", fall back to original inner content.
	inBreakout := `<svg><script><![CDATA[  const x = "BAD_CDATA";  ]]></script></svg>`
	gotBreakout, err := m.String("image/svg+xml", inBreakout)
	c.Assert(err, qt.IsNil)
	c.Assert(gotBreakout, qt.Equals, inBreakout)
}

func isValidXML(b []byte) bool {
	dec := xml.NewDecoder(bytes.NewReader(b))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			return true
		}
		if err != nil {
			return false
		}
	}
}

func FuzzXMLMinifier(f *testing.F) {
	seeds := []string{
		`<?xml version="1.0"?><root><!-- c --><a>  1  </a><b x="1" /></root>`,
		`<svg viewBox="0 0 10 10"><text>  hi  </text><style><![CDATA[a>b{}]]></style></svg>`,
		`<!DOCTYPE x [ <!ENTITY a "1 > 2"> ]><x>&a;</x>`,
		`<a xml:space="preserve">  <b xml:space="default"> c </b>  </a>`,
		`<<//</<!--<![CDATA[`,
		`<A 0/=>`,
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}

	m, err := myminify.New(myminify.Options{})
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		for _, mt := range []string{"text/xml", "image/svg+xml"} {
			out1, err := m.Bytes(mt, src)
			if err != nil {
				t.Fatalf("%s unexpected error: %v", mt, err)
			}
			out2, err := m.Bytes(mt, out1)
			if err != nil {
				t.Fatalf("%s unexpected error on second pass: %v", mt, err)
			}
			if !bytes.Equal(out1, out2) {
				t.Fatalf("%s not idempotent:\nsrc:  %q\nout1: %q\nout2: %q", mt, src, out1, out2)
			}
		}
	})
}

func BenchmarkXMLMinifier(b *testing.B) {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0">
  <channel>
    <title>Hugo Benchmark Feed</title>
    <link>https://gohugo.io/</link>
`)
	for range 100 {
		sb.WriteString(`
    <!-- item -->
    <item>
      <title>
        Fast Static Sites with Hugo
      </title>
      <link>https://gohugo.io/posts/fast/</link>
      <pubDate>Sun, 20 Dec 2026 12:00:00 +0000</pubDate>
      <description><![CDATA[<p>Hello world from Hugo.</p>]]></description>
    </item>
`)
	}
	sb.WriteString("  </channel>\n</rss>\n")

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
		dst, err = m.Append("application/rss+xml", dst[:0], src)
		if err != nil {
			b.Fatal(err)
		}
	}
}
