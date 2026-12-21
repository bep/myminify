package myminify

import (
	"bytes"
	"fmt"
	"hash/maphash"
	"io"
	"strings"
	"sync"
)

// Minifier minifies src and appends the result to dst.
// Implementations must be safe for concurrent use.
type Minifier interface {
	Append(dst, src []byte) ([]byte, error)
}

// MinifierFunc adapts a function to the Minifier interface.
type MinifierFunc func(dst, src []byte) ([]byte, error)

// Append calls f(dst, src).
func (f MinifierFunc) Append(dst, src []byte) ([]byte, error) {
	return f(dst, src)
}

// Cache caches minified outputs keyed by a hash of the format and input.
// Implementations must be safe for concurrent use when M is used concurrently.
type Cache interface {
	GetOrCreate(key uint64, create func() ([]byte, error)) ([]byte, error)
}

// CacheFunc adapts a function to the Cache interface.
type CacheFunc func(key uint64, create func() ([]byte, error)) ([]byte, error)

// GetOrCreate calls f(key, create).
func (f CacheFunc) GetOrCreate(key uint64, create func() ([]byte, error)) ([]byte, error) {
	return f(key, create)
}

// FormatConfig configures minification and optional caching for a media type.
type FormatConfig struct {
	// Minifier sets or overrides the minifier for this media type. Required.
	Minifier Minifier

	// Cache attaches an optional in-memory cache hook for this media type.
	Cache Cache
}

// Options configures a new M instance.
// The zero value enables all built-in default minifiers (HTML, JSON, XML, SVG)
// with no caching.
type Options struct {
	// Formats configures per-media-type minifiers and optional cache hooks.
	// Keys are media types such as "text/html", "text/css", "text/javascript",
	// "application/json", "text/xml", or "image/svg+xml".
	// Every entry must have a non-nil Minifier.
	Formats map[string]FormatConfig

	// HTML configures the default built-in HTML minifier when "text/html" is
	// not explicitly provided in Formats.
	HTML HTMLOptions

	// XML configures the default built-in XML minifier when "text/xml" is
	// not explicitly provided in Formats.
	XML XMLOptions

	// SVG configures the default built-in SVG minifier when "image/svg+xml" is
	// not explicitly provided in Formats.
	SVG XMLOptions
}

type formatEntry struct {
	minifier Minifier
	cache    Cache
}

// M dispatches minification by media type with optional per-format caching.
// M is immutable once created and safe for concurrent use.
type M struct {
	seed    maphash.Seed
	formats map[string]formatEntry
}

// New returns an immutable M configured according to opts.
func New(opts Options) (*M, error) {
	m := &M{
		seed:    maphash.MakeSeed(),
		formats: make(map[string]formatEntry, len(opts.Formats)+4),
	}

	for rawMT, cfg := range opts.Formats {
		if cfg.Minifier == nil {
			return nil, fmt.Errorf("myminify: format %q has nil Minifier", rawMT)
		}
		mt := normalizeMediaType(rawMT)
		m.formats[mt] = formatEntry{
			minifier: cfg.Minifier,
			cache:    cfg.Cache,
		}
	}

	// Register built-in defaults if not already provided in opts.Formats.
	if _, ok := m.formats["text/html"]; !ok {
		m.formats["text/html"] = formatEntry{
			minifier: &htmlMinifier{m: m, opts: opts.HTML},
			cache:    opts.HTML.Cache,
		}
	}
	if _, ok := m.formats["application/json"]; !ok {
		m.formats["application/json"] = formatEntry{
			minifier: &jsonMinifier{},
		}
	}
	if _, ok := m.formats["text/xml"]; !ok {
		m.formats["text/xml"] = formatEntry{
			minifier: &xmlMinifier{m: m, opts: opts.XML},
			cache:    opts.XML.Cache,
		}
	}
	if _, ok := m.formats["image/svg+xml"]; !ok {
		m.formats["image/svg+xml"] = formatEntry{
			minifier: &xmlMinifier{m: m, opts: opts.SVG, svg: true},
			cache:    opts.SVG.Cache,
		}
	}

	return m, nil
}

// Append minifies src according to mediaType and appends the result to dst.
// If no minifier is registered for mediaType, src is appended unmodified.
func (m *M) Append(mediaType string, dst, src []byte) ([]byte, error) {
	if len(src) == 0 {
		return dst, nil
	}
	resolved, entry := m.lookup(mediaType)
	if entry.minifier == nil {
		return append(dst, src...), nil
	}
	return m.appendEntry(resolved, entry, dst, src)
}

func (m *M) appendEntry(resolved string, entry formatEntry, dst, src []byte) ([]byte, error) {
	if entry.cache != nil {
		var h maphash.Hash
		h.SetSeed(m.seed)
		h.WriteString(resolved)
		h.WriteByte(0)
		h.Write(src)
		key := h.Sum64()

		val, err := entry.cache.GetOrCreate(key, func() ([]byte, error) {
			return entry.minifier.Append(nil, src)
		})
		if err != nil {
			return dst, err
		}
		return append(dst, val...), nil
	}
	return entry.minifier.Append(dst, src)
}

// Bytes minifies src according to mediaType and returns the minified bytes.
// If no minifier is registered for mediaType, a copy of src is returned.
func (m *M) Bytes(mediaType string, src []byte) ([]byte, error) {
	if len(src) == 0 {
		return nil, nil
	}
	dst := make([]byte, 0, len(src))
	return m.Append(mediaType, dst, src)
}

// String minifies src according to mediaType and returns the minified string.
func (m *M) String(mediaType string, src string) (string, error) {
	if len(src) == 0 {
		return "", nil
	}
	out, err := m.Bytes(mediaType, []byte(src))
	if err != nil {
		return "", err
	}
	return string(out), nil
}

const maxPooledBufCap = 1 << 20 // 1 MiB

var bufPool = sync.Pool{
	New: func() any {
		return new(bytes.Buffer)
	},
}

func getBuffer() *bytes.Buffer {
	return bufPool.Get().(*bytes.Buffer)
}

func putBuffer(b *bytes.Buffer) {
	if b.Cap() > maxPooledBufCap {
		return
	}
	b.Reset()
	bufPool.Put(b)
}

type bytesProvider interface {
	Bytes() []byte
}

// Minify reads from r, minifies according to mediaType, and writes to w.
// If no minifier is registered for mediaType, r is copied directly to w.
func (m *M) Minify(mediaType string, w io.Writer, r io.Reader) error {
	resolved, entry := m.lookup(mediaType)
	if entry.minifier == nil {
		_, err := io.Copy(w, r)
		return err
	}

	var src []byte
	if bp, ok := r.(bytesProvider); ok {
		src = bp.Bytes()
	} else {
		srcBuf := getBuffer()
		defer putBuffer(srcBuf)
		if _, err := srcBuf.ReadFrom(r); err != nil {
			return err
		}
		src = srcBuf.Bytes()
	}
	if len(src) == 0 {
		return nil
	}

	// Fast path: when writing to a distinct *bytes.Buffer, append directly into
	// its spare capacity to avoid pooling and a second copy.
	if wb, ok := w.(*bytes.Buffer); ok && any(wb) != any(r) {
		wb.Grow(len(src))
		out, err := m.appendEntry(resolved, entry, wb.AvailableBuffer(), src)
		if err != nil {
			return err
		}
		_, err = wb.Write(out)
		return err
	}

	dstBuf := getBuffer()
	defer putBuffer(dstBuf)
	dstBuf.Grow(len(src))

	out, err := m.appendEntry(resolved, entry, dstBuf.AvailableBuffer(), src)
	if err != nil {
		return err
	}
	_, err = w.Write(out)
	return err
}

func (m *M) hasMinifier(mediaType string) bool {
	if m == nil {
		return false
	}
	_, entry := m.lookup(mediaType)
	return entry.minifier != nil
}

func (m *M) lookup(mediaType string) (string, formatEntry) {
	mt := normalizeMediaType(mediaType)
	if entry, ok := m.formats[mt]; ok {
		return mt, entry
	}
	if fallback := fallbackMediaType(mt); fallback != "" {
		if entry, ok := m.formats[fallback]; ok {
			return fallback, entry
		}
	}
	return mt, formatEntry{}
}

func normalizeMediaType(mt string) string {
	if i := strings.IndexByte(mt, ';'); i >= 0 {
		mt = mt[:i]
	}
	mt = strings.TrimSpace(mt)
	// Fast path: check if already lowercase ASCII.
	needsLower := false
	for i := 0; i < len(mt); i++ {
		c := mt[i]
		if c >= 'A' && c <= 'Z' {
			needsLower = true
			break
		}
	}
	if needsLower {
		mt = strings.ToLower(mt)
	}
	switch mt {
	case "application/javascript", "application/ecmascript", "text/ecmascript":
		return "text/javascript"
	case "application/xml":
		return "text/xml"
	}
	return mt
}

func fallbackMediaType(mt string) string {
	if strings.HasSuffix(mt, "+json") {
		return "application/json"
	}
	if strings.HasSuffix(mt, "+xml") {
		return "text/xml"
	}
	return ""
}
