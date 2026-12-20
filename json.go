package myminify

// jsonMinifier is a fast, lossless streaming JSON minifier.
//
// It removes all RFC 8259 ASCII whitespace outside string literals while
// leaving string contents, escapes, numbers, and key ordering untouched.
type jsonMinifier struct{}

// Append minifies JSON src and appends the result to dst.
func (j *jsonMinifier) Append(dst, src []byte) ([]byte, error) {
	n := len(src)
	i := 0
	for i < n {
		c := src[i]
		// Skip RFC 8259 whitespace outside strings.
		if isJSONSpace(c) {
			i++
			for i < n && isJSONSpace(src[i]) {
				i++
			}
			continue
		}

		// Copy string literals verbatim, respecting backslash escapes.
		if c == '"' {
			start := i
			i++
			for i < n {
				sc := src[i]
				if sc == '\\' {
					i += 2
					continue
				}
				if sc == '"' {
					i++
					break
				}
				i++
			}
			if i > n {
				i = n
			}
			dst = append(dst, src[start:i]...)
			continue
		}

		// Copy non-whitespace, non-string tokens in bulk.
		start := i
		i++
		for i < n && src[i] != '"' && !isJSONSpace(src[i]) {
			i++
		}
		dst = append(dst, src[start:i]...)
	}
	return dst, nil
}

// isJSONSpace reports whether b is RFC 8259 JSON whitespace.
func isJSONSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}
