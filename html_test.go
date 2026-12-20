package myminify_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/bep/myminify"
	qt "github.com/frankban/quicktest"
)

func TestHTMLMinifier(t *testing.T) {
	c := qt.New(t)
	m, err := myminify.New(myminify.Options{})
	c.Assert(err, qt.IsNil)

	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "full hugo-like page",
			in: `<!DOCTYPE html>
<html lang="en">
  <head>
    <meta charset="utf-8">
    <title>
      My   Hugo   Page
    </title>
    <link rel="stylesheet" href="/style.css">
  </head>
  <body>
    <!-- header comment -->
    <header>
      <nav>
        <a href="/">Home</a>
        <a href="/about">About</a>
      </nav>
    </header>
    <main>
      <h1>Hello   World</h1>
      <p>
        This is <strong>bold</strong> and <em>italic</em>.
      </p>
    </main>
  </body>
</html>
`,
			want: `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><title>My Hugo Page</title><link rel="stylesheet" href="/style.css"></head><body><header><nav><a href="/">Home</a> <a href="/about">About</a></nav></header><main><h1>Hello World</h1><p>This is <strong>bold</strong> and <em>italic</em>.</p></main></body></html>`,
		},
		{
			name: "inline whitespace preserved",
			in:   `<p><span>hello</span> <span>world</span></p>`,
			want: `<p><span>hello</span> <span>world</span></p>`,
		},
		{
			name: "inline whitespace inside span preserved",
			in:   `<p>Hello<span> world</span>!</p>`,
			want: `<p>Hello<span> world</span>!</p>`,
		},
		{
			name: "inline whitespace before closing tag preserved",
			in:   `<p><span>hello </span>world</p>`,
			want: `<p><span>hello </span>world</p>`,
		},
		{
			name: "inline elements with newlines collapse to single space",
			in:   `<div>  <img src="a.png">   <img src="b.png">  </div>`,
			want: `<div><img src="a.png"> <img src="b.png"></div>`,
		},
		{
			name: "nbsp preserved",
			in:   "<p>Hello\u00a0\u00a0World</p>",
			want: "<p>Hello\u00a0\u00a0World</p>",
		},
		{
			name: "comments stripped without merging words",
			in:   `<p>hello <!-- mid --> world</p>`,
			want: `<p>hello world</p>`,
		},
		{
			name: "comment between touching spans does not add space",
			in:   `<p><span>hello</span><!-- mid --><span>world</span></p>`,
			want: `<p><span>hello</span><span>world</span></p>`,
		},
		{
			name: "comment with space on one side preserves space",
			in:   `<p>hello<!-- mid --> world</p>`,
			want: `<p>hello world</p>`,
		},
		{
			name: "empty HTML5 comment forms and --!>",
			in:   `<div><!-->a<!--->b<!-- c --!>d</div>`,
			want: `<div>abd</div>`,
		},
		{
			name: "unclosed comment left verbatim",
			in:   `<p>ok</p><!-- unclosed`,
			want: `<p>ok</p><!-- unclosed`,
		},
		{
			name: "doctype compacted",
			in:   "<!DOCTYPE   html\n  PUBLIC  \"-//W3C//DTD HTML 4.01//EN\"   \"http://www.w3.org/TR/html4/strict.dtd\" >\n<html></html>",
			want: `<!DOCTYPE html PUBLIC "-//W3C//DTD HTML 4.01//EN" "http://www.w3.org/TR/html4/strict.dtd"><html></html>`,
		},
		{
			name: "attribute whitespace cleaned without rewriting values",
			in:   `<div   class = "foo  bar"   data-expr = 'a > b'   @click="x = 1"  disabled  >ok</div>`,
			want: `<div class="foo  bar" data-expr='a > b' @click="x = 1" disabled>ok</div>`,
		},
		{
			name: "unquoted attribute ending with slash",
			in:   `<a href=https://example.com/>link</a>`,
			want: `<a href=https://example.com/>link</a>`,
		},
		{
			name: "unquoted attribute before self-closing keeps space",
			in:   `<input value=foo />`,
			want: `<input value=foo />`,
		},
		{
			name: "quoted attribute before self-closing drops space",
			in:   `<input value="foo" />`,
			want: `<input value="foo"/>`,
		},
		{
			name: "closing tag trailing whitespace stripped",
			in:   `<div>hello</div  >`,
			want: `<div>hello</div>`,
		},
		{
			name: "pre preserves all whitespace and inner tags",
			in:   "<div>\n  <pre><code>\n  func main() {\n    //   keep  spaces\n  }\n</code></pre>\n</div>",
			want: "<div><pre><code>\n  func main() {\n    //   keep  spaces\n  }\n</code></pre></div>",
		},
		{
			name: "pre with nested pre and closing tag in attribute",
			in:   `<pre><span data-x="</pre>">  keep  </span><pre>  inner  </pre>  after  </pre>  <p>ok</p>`,
			want: `<pre><span data-x="</pre>">  keep  </span><pre>  inner  </pre>  after  </pre><p>ok</p>`,
		},
		{
			name: "textarea preserves content and keeps inline space before it",
			in:   `<p><label>Bio:</label>   <textarea>  <b>not a tag</b>\n  line 2  </textarea></p>`,
			want: `<p><label>Bio:</label> <textarea>  <b>not a tag</b>\n  line 2  </textarea></p>`,
		},
		{
			name: "empty script and style bodies trimmed",
			in:   `<head>  <script src="/app.js">   </script>  <style>  </style>  </head>`,
			want: `<head><script src="/app.js"></script><style></style></head>`,
		},
		{
			name: "script without registered JS minifier passed through untouched",
			in:   "<head>\n  <script>\n    const s = `\n      keep\n    `;\n  </script>\n</head>",
			want: "<head><script>\n    const s = `\n      keep\n    `;\n  </script></head>",
		},
		{
			name: "script inside body preserves inline word spacing",
			in:   `<p><span>a</span> <script>x()</script> <span>b</span></p>`,
			want: `<p><span>a</span> <script>x()</script> <span>b</span></p>`,
		},
		{
			name: "literal less-than signs in text",
			in:   `<p>if a < b and 1 <2 or </ 3</p>`,
			want: `<p>if a < b and 1 <2 or </ 3</p>`,
		},
		{
			name: "inline svg minified with built-in svg minifier preserving text",
			in:   `<p>Icon:  <svg viewBox="0 0 10 10"  >  <text>  keep   spaces  </text>  </svg></p>`,
			want: `<p>Icon: <svg viewBox="0 0 10 10"><text>  keep   spaces  </text></svg></p>`,
		},
		{
			name: "inline json-ld minified with built-in json minifier",
			in:   "<head>\n  <script type=\"application/ld+json\">\n    {\n      \"@context\": \"https://schema.org\",\n      \"name\": \"My  Site\"\n    }\n  </script>\n</head>",
			want: `<head><script type="application/ld+json">{"@context":"https://schema.org","name":"My  Site"}</script></head>`,
		},
		{
			name: "nested svg and script inside svg",
			in:   `<div><svg><script>var s = "<svg>";</script><svg><path d="M0 0"/></svg></svg>  <p>after</p></div>`,
			want: `<div><svg><script>var s = "<svg>";</script><svg><path d="M0 0"/></svg></svg><p>after</p></div>`,
		},
		{
			name: "malformed unclosed tag left verbatim",
			in:   `<p>ok</p><div class="unclosed`,
			want: `<p>ok</p><div class="unclosed`,
		},
		{
			name: "cdata and processing instruction preserved",
			in:   `<?xml version="1.0"?><div><![CDATA[  a   b  ]]></div>`,
			want: `<?xml version="1.0"?><div><![CDATA[  a   b  ]]></div>`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := m.String("text/html", tc.in)
			c.Assert(err, qt.IsNil)
			c.Assert(got, qt.Equals, tc.want)

			// Verify idempotency: minifying again produces the exact same result.
			got2, err := m.String("text/html", got)
			c.Assert(err, qt.IsNil)
			c.Assert(got2, qt.Equals, got)
		})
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
			"application/json": {
				Minifier: myminify.MinifierFunc(func(dst, src []byte) ([]byte, error) {
					return append(dst, bytes.ReplaceAll(bytes.TrimSpace(src), []byte(" "), nil)...), nil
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

func BenchmarkHTMLMinifier(b *testing.B) {
	// Build a realistic ~30 KB Hugo-style HTML page with Go-template indentation,
	// comments, nav links, article paragraphs, code blocks, and JSON-LD.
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
