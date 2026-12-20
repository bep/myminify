package myminify_test

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/bep/myminify"
	qt "github.com/frankban/quicktest"
)

func TestRegistryAndPassthrough(t *testing.T) {
	c := qt.New(t)
	m, err := myminify.New(myminify.Options{
		Formats: map[string]myminify.FormatConfig{
			"TEXT/JAVASCRIPT": {
				Minifier: myminify.MinifierFunc(func(dst, src []byte) ([]byte, error) {
					return append(dst, bytes.TrimSpace(src)...), nil
				}),
			},
			"application/json": {
				Minifier: myminify.MinifierFunc(func(dst, src []byte) ([]byte, error) {
					return append(dst, bytes.ReplaceAll(src, []byte(" "), nil)...), nil
				}),
			},
		},
	})
	c.Assert(err, qt.IsNil)

	// Unregistered content types pass through untouched.
	out, err := m.String("text/css", "body {\n  color: red;\n}\n")
	c.Assert(err, qt.IsNil)
	c.Assert(out, qt.Equals, "body {\n  color: red;\n}\n")

	out, err = m.String("application/octet-stream", "raw  bytes")
	c.Assert(err, qt.IsNil)
	c.Assert(out, qt.Equals, "raw  bytes")

	// Empty input.
	b, err := m.Bytes("text/html", nil)
	c.Assert(err, qt.IsNil)
	c.Assert(b, qt.HasLen, 0)

	// Media type normalization (uppercase, params, aliases).
	out, err = m.String("application/javascript; charset=utf-8", "  var x = 1;  ")
	c.Assert(err, qt.IsNil)
	c.Assert(out, qt.Equals, "var x = 1;")

	// +json structured suffix fallback.
	out, err = m.String("application/ld+json", `{ "a": 1 }`)
	c.Assert(err, qt.IsNil)
	c.Assert(out, qt.Equals, `{"a":1}`)

	// io.Reader / io.Writer convenience API.
	var buf bytes.Buffer
	err = m.Minify("text/html", &buf, strings.NewReader("<div>\n  <p>Hello</p>\n</div>"))
	c.Assert(err, qt.IsNil)
	c.Assert(buf.String(), qt.Equals, "<div><p>Hello</p></div>")
}

func TestNilMinifierError(t *testing.T) {
	c := qt.New(t)
	_, err := myminify.New(myminify.Options{
		Formats: map[string]myminify.FormatConfig{
			"text/css": {},
		},
	})
	c.Assert(err, qt.ErrorMatches, `.*nil Minifier.*`)
}

func TestOverrideBuiltInFormat(t *testing.T) {
	c := qt.New(t)
	m, err := myminify.New(myminify.Options{
		Formats: map[string]myminify.FormatConfig{
			"text/html": {
				Minifier: myminify.MinifierFunc(func(dst, src []byte) ([]byte, error) {
					return append(dst, "custom"...), nil
				}),
			},
		},
	})
	c.Assert(err, qt.IsNil)

	out, err := m.String("text/html", "<div>\n  <p>Hello</p>\n</div>")
	c.Assert(err, qt.IsNil)
	c.Assert(out, qt.Equals, "custom")
}

func TestBuiltInHTMLWithExplicitCacheDelegatesToParent(t *testing.T) {
	c := qt.New(t)
	var cacheCalls atomic.Int64
	m, err := myminify.New(myminify.Options{
		Formats: map[string]myminify.FormatConfig{
			"text/html": {
				Minifier: myminify.NewHTMLMinifier(myminify.HTMLOptions{}),
				Cache: myminify.CacheFunc(func(key uint64, create func() ([]byte, error)) ([]byte, error) {
					cacheCalls.Add(1)
					return create()
				}),
			},
			"text/css": {
				Minifier: myminify.MinifierFunc(func(dst, src []byte) ([]byte, error) {
					return append(dst, bytes.TrimSpace(src)...), nil
				}),
			},
		},
	})
	c.Assert(err, qt.IsNil)

	out, err := m.String("text/html", "<head>\n  <style>  body{}  </style>\n</head>")
	c.Assert(err, qt.IsNil)
	c.Assert(out, qt.Equals, "<head><style>body{}</style></head>")
	c.Assert(cacheCalls.Load(), qt.Equals, int64(1))
}

func TestCacheHook(t *testing.T) {
	c := qt.New(t)

	var cssCalls atomic.Int64
	var jsCalls atomic.Int64

	// Single shared cache across both CSS and JS to verify keys do not collide across formats.
	var mu sync.Mutex
	store := make(map[uint64][]byte)
	sharedCache := myminify.CacheFunc(func(key uint64, create func() ([]byte, error)) ([]byte, error) {
		mu.Lock()
		if v, ok := store[key]; ok {
			mu.Unlock()
			return v, nil
		}
		mu.Unlock()

		v, err := create()
		if err != nil {
			return nil, err
		}
		mu.Lock()
		store[key] = v
		mu.Unlock()
		return v, nil
	})

	m, err := myminify.New(myminify.Options{
		Formats: map[string]myminify.FormatConfig{
			"text/css": {
				Minifier: myminify.MinifierFunc(func(dst, src []byte) ([]byte, error) {
					cssCalls.Add(1)
					return append(dst, bytes.TrimSpace(src)...), nil
				}),
				Cache: sharedCache,
			},
			"text/javascript": {
				Minifier: myminify.MinifierFunc(func(dst, src []byte) ([]byte, error) {
					jsCalls.Add(1)
					return append(dst, bytes.TrimSpace(src)...), nil
				}),
				Cache: sharedCache,
			},
		},
	})
	c.Assert(err, qt.IsNil)

	page := `<html><head><style>  body{color:red}  </style><script>  body{color:red}  </script></head></html>`

	// Run multiple times across goroutines.
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10 {
				out, err := m.String("text/html", page)
				c.Check(err, qt.IsNil)
				c.Check(out, qt.Equals, `<html><head><style>body{color:red}</style><script>body{color:red}</script></head></html>`)
			}
		}()
	}
	wg.Wait()

	// Both formats ran (no cross-format collision) and were cached across 80 renders.
	c.Assert(cssCalls.Load() >= 1 && cssCalls.Load() <= 8, qt.IsTrue)
	c.Assert(jsCalls.Load() >= 1 && jsCalls.Load() <= 8, qt.IsTrue)
	c.Assert(len(store), qt.Equals, 2)
}

func TestCacheHookErrorPropagation(t *testing.T) {
	c := qt.New(t)

	wantErr := errors.New("boom")
	m, err := myminify.New(myminify.Options{
		Formats: map[string]myminify.FormatConfig{
			"text/css": {
				Minifier: myminify.MinifierFunc(func(dst, src []byte) ([]byte, error) {
					return dst, wantErr
				}),
				Cache: myminify.CacheFunc(func(key uint64, create func() ([]byte, error)) ([]byte, error) {
					return create()
				}),
			},
		},
	})
	c.Assert(err, qt.IsNil)

	_, err = m.String("text/html", `<style>body{}</style>`)
	c.Assert(err, qt.ErrorIs, wantErr)
}

type customBytesReader struct {
	*bytes.Reader
	b []byte
}

func (r customBytesReader) Bytes() []byte { return r.b }

func TestMinifyStream(t *testing.T) {
	c := qt.New(t)
	m, err := myminify.New(myminify.Options{})
	c.Assert(err, qt.IsNil)

	// Custom Bytes() reader (like Hugo's transform.BytesReader).
	raw := []byte("<div>\n  <p>Hello</p>\n</div>")
	var dst bytes.Buffer
	err = m.Minify("text/html", &dst, customBytesReader{Reader: bytes.NewReader(raw), b: raw})
	c.Assert(err, qt.IsNil)
	c.Assert(dst.String(), qt.Equals, "<div><p>Hello</p></div>")

	// Generic io.Reader.
	dst.Reset()
	err = m.Minify("text/html", &dst, strings.NewReader("<div>\n  <p>World</p>\n</div>"))
	c.Assert(err, qt.IsNil)
	c.Assert(dst.String(), qt.Equals, "<div><p>World</p></div>")

	// Empty input.
	dst.Reset()
	err = m.Minify("text/html", &dst, strings.NewReader(""))
	c.Assert(err, qt.IsNil)
	c.Assert(dst.Len(), qt.Equals, 0)

	// Unregistered format copies directly without modification.
	dst.Reset()
	err = m.Minify("text/plain", &dst, strings.NewReader("keep   me\n"))
	c.Assert(err, qt.IsNil)
	c.Assert(dst.String(), qt.Equals, "keep   me\n")

	// Large (> 1 MiB) input exercises maxPooledBufCap eviction without error.
	large := strings.Repeat("<p>  hello   world  </p>\n", 50000) // ~1.25 MB
	dst.Reset()
	err = m.Minify("text/html", &dst, strings.NewReader(large))
	c.Assert(err, qt.IsNil)
	c.Assert(dst.Len() < len(large), qt.IsTrue)

	// Read and write error propagation.
	readErr := errors.New("read failed")
	err = m.Minify("text/html", &dst, errReader{err: readErr})
	c.Assert(err, qt.ErrorIs, readErr)

	writeErr := errors.New("write failed")
	err = m.Minify("text/html", errWriter{err: writeErr}, strings.NewReader("<p>hi</p>"))
	c.Assert(err, qt.ErrorIs, writeErr)
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

type errWriter struct{ err error }

func (e errWriter) Write([]byte) (int, error) { return 0, e.err }

func TestStandaloneMinifiers(t *testing.T) {
	c := qt.New(t)

	out, err := myminify.NewHTMLMinifier(myminify.HTMLOptions{}).Append(nil, []byte("<div>\n  <p>Hi</p>\n  <svg>  <path/>  </svg>\n</div>"))
	c.Assert(err, qt.IsNil)
	c.Assert(string(out), qt.Equals, "<div><p>Hi</p><svg>  <path/>  </svg></div>")

	out, err = myminify.NewXMLMinifier(myminify.XMLOptions{}).Append(nil, []byte("<root>\n  <!-- c -->\n  <a> 1 </a>\n</root>"))
	c.Assert(err, qt.IsNil)
	c.Assert(string(out), qt.Equals, "<root><a>1</a></root>")

	out, err = myminify.NewSVGMinifier(myminify.XMLOptions{}).Append(nil, []byte("<svg viewBox=\"0 0 10 10\">\n  <text>  hi  </text>\n  <style>  a{}  </style>\n</svg>"))
	c.Assert(err, qt.IsNil)
	c.Assert(string(out), qt.Equals, `<svg viewBox="0 0 10 10"><text>  hi  </text><style>  a{}  </style></svg>`)

	out, err = myminify.NewJSONMinifier().Append(nil, []byte("{\n  \"a\": 1\n}"))
	c.Assert(err, qt.IsNil)
	c.Assert(string(out), qt.Equals, `{"a":1}`)
}

func BenchmarkMinifyStream(b *testing.B) {
	src := []byte(strings.Repeat("<div>\n  <p>Hello <strong>world</strong>!</p>\n</div>\n", 500))
	m, err := myminify.New(myminify.Options{})
	if err != nil {
		b.Fatal(err)
	}

	b.Run("BytesBuffer", func(b *testing.B) {
		srcBuf := bytes.NewBuffer(src)
		var dstBuf bytes.Buffer
		dstBuf.Grow(len(src))
		b.SetBytes(int64(len(src)))
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			dstBuf.Reset()
			if err := m.Minify("text/html", &dstBuf, srcBuf); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("GenericReader", func(b *testing.B) {
		r := bytes.NewReader(src)
		b.SetBytes(int64(len(src)))
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			r.Reset(src)
			if err := m.Minify("text/html", io.Discard, r); err != nil {
				b.Fatal(err)
			}
		}
	})
}
