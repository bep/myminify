[![Tests on Linux, MacOS and Windows](https://github.com/bep/myminify/workflows/Test/badge.svg)](https://github.com/bep/myminify/actions?query=workflow:Test)
[![GoDoc](https://godoc.org/github.com/bep/myminify?status.svg)](https://godoc.org/github.com/bep/myminify)

# myminify

A fast, conservative, zero-dependency Go minifier built around simple, safe rules ("when in doubt, leave it as-is") and pluggable per-format minifiers and cache hooks.

## Built-in Formats

* **HTML** (`text/html`): Strips comments, safely collapses whitespace (preserving inline spacing, `\u00A0`, `<pre>`, `<textarea>`, `<xmp>`, `<listing>`), and compacts inter-attribute whitespace. Never omits tags, unquotes attributes, or rewrites attribute values. Delegates inline `<script>` (including JSON-LD, `importmap`, `speculationrules`), `<style>`, and `<svg>` blocks, keeping the original if the minified output could be read as markup (e.g. an unescaped `\u003c`).
* **JSON** (`application/json`, `*+json`): Losslessly strips RFC 8259 whitespace outside strings.
* **XML** (`text/xml`, `application/xml`, `*+xml`): Strips comments, drops inter-tag whitespace outside `xml:space="preserve"`, preserves CDATA/PIs/DOCTYPEs verbatim.
* **SVG** (`image/svg+xml`): XML-based minification that preserves case-sensitivity and `<text>`/`<tspan>`/`<textPath>` whitespace without rewriting SVG path geometry. Delegates inline `<style>` and `<script>` blocks, unless they contain markup characters (`<`, `&`) outside of CDATA.

Any media type without a registered minifier passes through unmodified.

## CSS and JavaScript

`myminify` intentionally does **not** include built-in minifiers for **CSS** (`text/css`) or **JavaScript** (`text/javascript`). Modern CSS and JS have complex, fast-moving grammars where naive rule sets break easily.

Instead, plug in [esbuild](https://github.com/evanw/esbuild)'s `api.Transform` via `Options.Formats`, optionally paired with a `Cache` hook so repeated inline `<style>` and `<script>` blocks across pages are only minified once.

## Usage

### Basic

```go
m, err := myminify.New(myminify.Options{})
if err != nil {
	log.Fatal(err)
}

out, err := m.String("text/html", "<div>\n  <p>Hello   <strong>world</strong>!</p>\n</div>")
// out == "<div><p>Hello <strong>world</strong>!</p></div>"
```

`M` is immutable once created and safe for concurrent use, exposing `Append`, `Bytes`, `String`, and pooled streaming `Minify(mediaType, w, r)`.

### Plugging in esbuild for CSS & JS (with optional caching)

```go
func esbuildMinifier(loader api.Loader) myminify.Minifier {
	return myminify.MinifierFunc(func(dst, src []byte) ([]byte, error) {
		res := api.Transform(string(src), api.TransformOptions{
			Loader:           loader,
			MinifyWhitespace: true,
			MinifySyntax:     true,
		})
		if len(res.Errors) > 0 {
			return append(dst, src...), nil
		}
		return append(dst, bytes.TrimSuffix(res.Code, []byte("\n"))...), nil
	})
}

m, err := myminify.New(myminify.Options{
	SVG: myminify.XMLOptions{
		Cache: myCache, // optional myminify.Cache (e.g. LRU)
	},
	Formats: map[string]myminify.FormatConfig{
		"text/css": {
			Minifier: esbuildMinifier(api.LoaderCSS),
			Cache:    myCache,
		},
		"text/javascript": {
			Minifier: esbuildMinifier(api.LoaderJS),
			Cache:    myCache,
		},
	},
})
```
