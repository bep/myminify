package myminify_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/bep/myminify"
	qt "github.com/frankban/quicktest"
)

func TestHTMLMalformedEOF(t *testing.T) {
	c := qt.New(t)
	m, err := myminify.New(myminify.Options{})
	c.Assert(err, qt.IsNil)

	for _, in := range []string{
		`<p>ok</p><!-- unclosed`,
		`<p>ok</p><div class="unclosed`,
		`<p>ok</p><div`,
		`<pre>unclosed`,
	} {
		got, err := m.String("text/html", in)
		c.Assert(err, qt.IsNil)
		c.Assert(got, qt.Equals, in)
	}
}

func TestHTMLKeepComments(t *testing.T) {
	c := qt.New(t)
	m, err := myminify.New(myminify.Options{
		HTML: myminify.HTMLOptions{KeepComments: true},
	})
	c.Assert(err, qt.IsNil)

	out, err := m.String("text/html", "<div>\n  <!-- keep me -->\n  <p>hi</p>\n</div>")
	c.Assert(err, qt.IsNil)
	c.Assert(out, qt.Equals, "<div><!-- keep me --><p>hi</p></div>")
}

func TestHTMLSubMinifierDelegationAndGuards(t *testing.T) {
	c := qt.New(t)
	m, err := myminify.New(myminify.Options{
		Formats: map[string]myminify.FormatConfig{
			"text/css": {
				Minifier: myminify.MinifierFunc(func(dst, src []byte) ([]byte, error) {
					return append(dst, bytes.TrimSpace(src)...), nil
				}),
			},
			"text/javascript": {
				Minifier: myminify.MinifierFunc(func(dst, src []byte) ([]byte, error) {
					// Simulate an aggressive minifier that unescapes <\/script> -> </script>.
					out := bytes.ReplaceAll(bytes.TrimSpace(src), []byte(`<\/script>`), []byte(`</script>`))
					return append(dst, out...), nil
				}),
			},
			"image/svg+xml": {
				Minifier: myminify.MinifierFunc(func(dst, src []byte) ([]byte, error) {
					return append(dst, []byte("<svg>min</svg>")...), nil
				}),
			},
		},
	})
	c.Assert(err, qt.IsNil)

	// JS, CSS, JSON-LD, importmap, SVG all delegated; text/template untouched.
	in := `<head>
  <style>  body { color: red; }  </style>
  <script>  console.log(1);  </script>
  <script type="module">  import x from './x.js';  </script>
  <script type="application/ld+json">  { "a": 1 }  </script>
  <script type="importmap">  { "imports": {} }  </script>
  <script type="text/template">  <div>  keep  </div>  </script>
</head>
<body>
  <svg viewBox="0 0 10 10"><path d="M0 0"/></svg>
</body>`
	want := `<head><style>body { color: red; }</style><script>console.log(1);</script><script type="module">import x from './x.js';</script><script type="application/ld+json">{"a":1}</script><script type="importmap">{"imports":{}}</script><script type="text/template">  <div>  keep  </div>  </script></head><body><svg>min</svg></body>`

	got, err := m.String("text/html", in)
	c.Assert(err, qt.IsNil)
	c.Assert(got, qt.Equals, want)

	// Breakout guard: if JS minifier turns <\/script> into </script>, fall back to original.
	inBreakout := `<script>  const s = "<\/script>";  </script><p>after</p>`
	gotBreakout, err := m.String("text/html", inBreakout)
	c.Assert(err, qt.IsNil)
	c.Assert(gotBreakout, qt.Equals, `<script>  const s = "<\/script>";  </script><p>after</p>`)
}

func FuzzHTMLMinifier(f *testing.F) {
	seeds := []string{
		`<!DOCTYPE html><html><head><title>Hi</title></head><body><p>Hello <b>world</b></p></body></html>`,
		`<pre>  <span>  a  </span> </pre>`,
		`<script>const x = "</scr" + "ipt>";</script>`,
		`<style>body { content: "</style>"; }</style>`,
		`<svg viewBox="0 0 10 10"><g><text>hi</text></g></svg>`,
		`<!-- comment --><!--><!---><!-- x --!>`,
		`<div a="1 > 2" b='3 < 4' c=5/ >`,
		`<<//</<!<!---->`,
		`<pre ></`,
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
		out1, err := m.Bytes("text/html", src)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		out2, err := m.Bytes("text/html", out1)
		if err != nil {
			t.Fatalf("unexpected error on second pass: %v", err)
		}
		if !bytes.Equal(out1, out2) {
			t.Fatalf("not idempotent:\nsrc:  %q\nout1: %q\nout2: %q", src, out1, out2)
		}
	})
}

func TestHTMLDOMEquivalence(t *testing.T) {
	c := qt.New(t)
	m, err := myminify.New(myminify.Options{})
	c.Assert(err, qt.IsNil)

	cases := []string{
		// Comment between literal '<' and tag-like text must not create a new tag (mXSS guard).
		`<p>a <<!-- comment -->script>alert(1)</script></p>`,
		`<p>a <<!-->b</p>`,
		// Comments splitting text nodes.
		`<p>hello <!-- one --> <!-- two --> world</p>`,
		// NBSP preserved.
		"<p>foo\u00a0\u00a0bar</p>",
		// Verbatim blocks.
		`<div><pre>  <span>  keep  </span>  </pre><textarea>  <b>raw</b>  </textarea></div>`,
		// SVG foreign content with case-sensitive attributes and text whitespace.
		`<div><svg viewBox="0 0 24 24"><linearGradient id="g"><stop offset="0%"/></linearGradient><text>  a   b  </text></svg></div>`,
		// Inline JSON-LD and empty script/style.
		`<head><script type="application/ld+json">{ "a": 1, "b": "x  y" }</script><script src="/a.js">  </script><style>  </style></head>`,
	}

	for _, in := range cases {
		out, err := m.String("text/html", in)
		c.Assert(err, qt.IsNil)
		if msg := diffHTMLDOM([]byte(in), []byte(out)); msg != "" {
			t.Errorf("DOM mismatch (%s):\nin:  %s\nout: %s", msg, in, out)
		}
	}
}

func BenchmarkHTMLMinifier(b *testing.B) {
	var sb strings.Builder
	sb.WriteString(`<!DOCTYPE html>
<html lang="en">
  <head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>
      Benchmark Page — Hugo Site
    </title>
    <link rel="stylesheet" href="/css/main.css">
    <script type="application/ld+json">
      { "@context": "https://schema.org", "@type": "Article", "headline": "Benchmark" }
    </script>
  </head>
  <body>
    <!-- Site Header -->
    <header class="site-header">
      <nav aria-label="Main navigation">
        <ul>
          <li><a href="/">Home</a></li>
          <li><a href="/posts/">Posts</a></li>
          <li><a href="/about/">About</a></li>
        </ul>
      </nav>
    </header>
    <main>
      <article>
        <h1>Building Fast Static Sites</h1>
`)
	for range 60 {
		sb.WriteString(`
        <!-- Section -->
        <section class="content-block">
          <h2>Section Heading</h2>
          <p>
            This is a paragraph with <a href="https://gohugo.io">a link</a>,
            <strong>strong text</strong>, and <em>emphasized text</em> across
            multiple lines of Go template output.
          </p>
          <pre><code class="language-go">
func hello() {
    fmt.Println("Hello, World!")
}
          </code></pre>
        </section>
`)
	}
	sb.WriteString(`
      </article>
    </main>
    <footer>
      <p>Copyright 2026</p>
    </footer>
  </body>
</html>
`)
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
		dst, err = m.Append("text/html", dst[:0], src)
		if err != nil {
			b.Fatal(err)
		}
	}
}
