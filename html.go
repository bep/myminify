package myminify

import (
	"bytes"
	"regexp"
	"strings"
)

// HTMLOptions configures the built-in HTML minifier.
type HTMLOptions struct {
	// KeepComments preserves HTML comments instead of stripping them.
	KeepComments bool

	// Cache attaches an optional in-memory cache hook for HTML.
	Cache Cache
}

// htmlMinifier is a fast, conservative, streaming HTML5 minifier.
//
// It strips comments, collapses whitespace safely (preserving inline spacing
// and whitespace-sensitive elements), cleans up inter-attribute whitespace,
// and delegates inline <script>, <style>, and <svg> blocks to the parent M
// registry when present. It never omits tags, unquotes attributes, or rewrites
// attribute values.
type htmlMinifier struct {
	m    *M
	opts HTMLOptions
}

// Append minifies HTML src and appends the result to dst.
func (h *htmlMinifier) Append(dst, src []byte) ([]byte, error) {
	n := len(src)
	i := 0

	// suppressSpace is true at document start, inside <head>, and immediately
	// after any block/structural tag. While true, whitespace in text is ignored.
	suppressSpace := true
	// pendingSpace records collapsed whitespace in text waiting to be emitted
	// before the next non-block token.
	pendingSpace := false
	inHead := false

	for i < n {
		c := src[i]

		// Fast path: plain text outside tags.
		if c != '<' {
			if isSpace(c) {
				i++
				for i < n && isSpace(src[i]) {
					i++
				}
				if !suppressSpace {
					pendingSpace = true
				}
				continue
			}

			if pendingSpace {
				dst = append(dst, ' ')
				pendingSpace = false
			}
			suppressSpace = false

			start := i
			i++
			for i < n && src[i] != '<' && !isSpace(src[i]) {
				i++
			}
			dst = append(dst, src[start:i]...)
			continue
		}

		// src[i] == '<'
		if i+1 >= n {
			if pendingSpace {
				dst = append(dst, ' ')
			}
			dst = append(dst, '<')
			break
		}

		next := src[i+1]

		// 1. Declarations, comments, CDATA: <! ... >
		if next == '!' {
			// Comment: <!-- ... -->
			if i+3 < n && src[i+2] == '-' && src[i+3] == '-' {
				end, found := findHTMLCommentEnd(src, i)
				if !found {
					// Unclosed comment: leave verbatim from here to EOF.
					if pendingSpace {
						dst = append(dst, ' ')
					}
					dst = append(dst, src[i:]...)
					break
				}
				// Keep the comment if requested, or if stripping it could merge a
				// preceding literal '<' or '</' with following text into a fake tag.
				keep := h.opts.KeepComments || (!pendingSpace && endsWithTagPrefix(dst))
				if keep {
					if pendingSpace {
						dst = append(dst, ' ')
						pendingSpace = false
					}
					dst = append(dst, src[i:end]...)
				}
				// When stripping comments, preserve pendingSpace and suppressSpace
				// across the comment so adjacent words aren't merged.
				i = end
				continue
			}

			// CDATA: <![CDATA[ ... ]]>
			if i+8 < n && bytes.Equal(src[i:i+9], cdataOpen) {
				end := bytes.Index(src[i+9:], cdataClose)
				if end < 0 {
					if pendingSpace {
						dst = append(dst, ' ')
					}
					dst = append(dst, src[i:]...)
					break
				}
				if pendingSpace {
					dst = append(dst, ' ')
					pendingSpace = false
				}
				suppressSpace = false
				endPos := i + 9 + end + 3
				dst = append(dst, src[i:endPos]...)
				i = endPos
				continue
			}

			// DOCTYPE: <!DOCTYPE ...>
			if i+8 < n && equalFoldASCII(src[i+2:i+9], "doctype") && (i+9 >= n || isSpace(src[i+9]) || src[i+9] == '>') {
				end, found := findTagEnd(src, i+9)
				if !found {
					dst = append(dst, src[i:]...)
					break
				}
				pendingSpace = false
				dst = appendCompactDoctype(dst, src[i:end])
				suppressSpace = true
				i = end
				continue
			}

			// Unknown/bogus declaration <! ... >: preserve verbatim.
			end, found := findTagEnd(src, i+2)
			if !found {
				if pendingSpace {
					dst = append(dst, ' ')
				}
				dst = append(dst, src[i:]...)
				break
			}
			if pendingSpace {
				dst = append(dst, ' ')
				pendingSpace = false
			}
			dst = append(dst, src[i:end]...)
			suppressSpace = false
			i = end
			continue
		}

		// 2. Processing instruction: <? ... ?>
		if next == '?' {
			end := bytes.Index(src[i+2:], piClose)
			if end < 0 {
				if pendingSpace {
					dst = append(dst, ' ')
				}
				dst = append(dst, src[i:]...)
				break
			}
			if pendingSpace {
				dst = append(dst, ' ')
				pendingSpace = false
			}
			endPos := i + 2 + end + 2
			dst = append(dst, src[i:endPos]...)
			i = endPos
			continue
		}

		// 3. Closing tag: </tagname ...>
		if next == '/' {
			if i+2 >= n || !isASCIIAlpha(src[i+2]) {
				// Not a valid closing tag (e.g. "</ 123"): treat '<' as literal text.
				if pendingSpace {
					dst = append(dst, ' ')
					pendingSpace = false
				}
				suppressSpace = false
				dst = append(dst, '<')
				i++
				continue
			}

			tagNameStart := i + 2
			j := tagNameStart + 1
			for j < n && !isSpace(src[j]) && src[j] != '>' {
				j++
			}
			tagName := src[tagNameStart:j]

			// Skip trailing whitespace before '>'.
			k := j
			for k < n && isSpace(src[k]) {
				k++
			}

			var tagEnd int
			var cleanClose bool
			if k < n && src[k] == '>' {
				tagEnd = k + 1
				cleanClose = true
			} else {
				// Unexpected characters inside close tag; scan safely to '>'.
				end, found := findTagEnd(src, j)
				if !found {
					if pendingSpace {
						dst = append(dst, ' ')
					}
					dst = append(dst, src[i:]...)
					break
				}
				tagEnd = end
			}

			if equalFoldASCII(tagName, "head") {
				inHead = false
			}

			block := inHead || isBlockTag(tagName)
			if block {
				pendingSpace = false
			} else if pendingSpace {
				dst = append(dst, ' ')
				pendingSpace = false
			}

			if cleanClose {
				dst = append(dst, '<', '/')
				dst = append(dst, tagName...)
				dst = append(dst, '>')
			} else {
				dst = append(dst, src[i:tagEnd]...)
			}

			suppressSpace = block
			i = tagEnd
			continue
		}

		// 4. Opening tag: <tagname ...>
		if !isASCIIAlpha(next) {
			// Not a valid tag start (e.g. "a < b" or "1<2"): emit '<' as literal text.
			if pendingSpace {
				dst = append(dst, ' ')
				pendingSpace = false
			}
			suppressSpace = false
			dst = append(dst, '<')
			i++
			continue
		}

		tagStart := i
		tagNameStart := i + 1
		j := tagNameStart + 1
		for j < n && !isSpace(src[j]) && src[j] != '>' && src[j] != '/' {
			j++
		}
		tagName := src[tagNameStart:j]

		// Handle inline <svg>...</svg> as a whole so it preserves SVG/XML semantics
		// and can be delegated/cached via "image/svg+xml".
		if equalFoldASCII(tagName, "svg") {
			openEnd, selfClosing, ok := scanOpenTagBounds(src, j)
			if !ok {
				if pendingSpace {
					dst = append(dst, ' ')
				}
				dst = append(dst, src[tagStart:]...)
				break
			}
			if pendingSpace {
				dst = append(dst, ' ')
				pendingSpace = false
			}
			suppressSpace = false

			if selfClosing {
				svgSlice := src[tagStart:openEnd]
				var err error
				dst, err = h.appendInline("image/svg+xml", dst, svgSlice)
				if err != nil {
					return dst, err
				}
				i = openEnd
				continue
			}

			svgEnd, found := findMatchingSVGEnd(src, openEnd)
			if !found {
				dst = append(dst, src[tagStart:]...)
				break
			}
			svgSlice := src[tagStart:svgEnd]
			var err error
			dst, err = h.appendInline("image/svg+xml", dst, svgSlice)
			if err != nil {
				return dst, err
			}
			i = svgEnd
			continue
		}

		isScript := equalFoldASCII(tagName, "script")
		isStyle := !isScript && equalFoldASCII(tagName, "style")
		isPre := !isScript && !isStyle && equalFoldASCII(tagName, "pre")
		isTextarea := !isScript && !isStyle && !isPre && equalFoldASCII(tagName, "textarea")
		isTitle := !isScript && !isStyle && !isPre && !isTextarea && equalFoldASCII(tagName, "title")
		isRawVerbatim := !isScript && !isStyle && !isPre && !isTextarea && !isTitle &&
			(equalFoldASCII(tagName, "xmp") || equalFoldASCII(tagName, "listing"))

		if equalFoldASCII(tagName, "head") {
			inHead = true
		} else if equalFoldASCII(tagName, "body") {
			inHead = false
		}

		block := inHead || isBlockTag(tagName)
		if block {
			pendingSpace = false
		} else if pendingSpace {
			dst = append(dst, ' ')
			pendingSpace = false
		}

		dstMark := len(dst)
		var scriptType []byte
		var selfClosing bool
		var tagEnd int
		var ok bool
		dst, tagEnd, scriptType, selfClosing, ok = appendOpenTag(dst, src, tagStart, tagName, j, isScript)
		if !ok {
			// Unclosed/malformed opening tag: preserve verbatim to EOF.
			dst = append(dst[:dstMark], src[tagStart:]...)
			break
		}

		i = tagEnd

		if selfClosing {
			suppressSpace = block
			continue
		}

		// Handle special content elements.
		switch {
		case isScript:
			contentEnd, closeStart, closeEnd, found := findRawEndTag(src, i, "script")
			if !found {
				dst = append(dst, src[i:]...)
				i = n
				continue
			}
			content := src[i:contentEnd]
			mt := classifyScriptType(scriptType)
			if mt != "" {
				if isAllSpace(content) {
					// Empty/whitespace-only script (e.g. <script src="..."></script>).
				} else {
					var err error
					dst, err = h.appendInlineGuarded(mt, dst, content, "script")
					if err != nil {
						return dst, err
					}
				}
			} else {
				// Unknown script type (template, shader, text/plain, etc.): leave verbatim.
				dst = append(dst, content...)
			}
			dst = appendCleanCloseTag(dst, src[closeStart:closeEnd])
			i = closeEnd
			suppressSpace = inHead

		case isStyle:
			contentEnd, closeStart, closeEnd, found := findRawEndTag(src, i, "style")
			if !found {
				dst = append(dst, src[i:]...)
				i = n
				continue
			}
			content := src[i:contentEnd]
			if !isAllSpace(content) {
				var err error
				dst, err = h.appendInlineGuarded("text/css", dst, content, "style")
				if err != nil {
					return dst, err
				}
			}
			dst = appendCleanCloseTag(dst, src[closeStart:closeEnd])
			i = closeEnd
			suppressSpace = inHead

		case isTextarea:
			contentEnd, closeStart, closeEnd, found := findRawEndTag(src, i, "textarea")
			if !found {
				dst = append(dst, src[i:]...)
				i = n
				continue
			}
			// Preserve textarea content verbatim.
			dst = append(dst, src[i:contentEnd]...)
			dst = appendCleanCloseTag(dst, src[closeStart:closeEnd])
			i = closeEnd
			suppressSpace = false

		case isTitle:
			contentEnd, closeStart, closeEnd, found := findRawEndTag(src, i, "title")
			if !found {
				dst = append(dst, src[i:]...)
				i = n
				continue
			}
			dst = appendCollapsedText(dst, src[i:contentEnd])
			dst = appendCleanCloseTag(dst, src[closeStart:closeEnd])
			i = closeEnd
			suppressSpace = true

		case isPre:
			preEnd, found := findMatchingPreEnd(src, i)
			if !found {
				dst = append(dst, src[i:]...)
				i = n
				continue
			}
			dst = append(dst, src[i:preEnd]...)
			i = preEnd
			suppressSpace = true

		case isRawVerbatim:
			endTagName := "xmp"
			if equalFoldASCII(tagName, "listing") {
				endTagName = "listing"
			}
			contentEnd, closeStart, closeEnd, found := findRawEndTag(src, i, endTagName)
			if !found {
				dst = append(dst, src[i:]...)
				i = n
				continue
			}
			dst = append(dst, src[i:contentEnd]...)
			dst = appendCleanCloseTag(dst, src[closeStart:closeEnd])
			i = closeEnd
			suppressSpace = true

		default:
			suppressSpace = block
		}
	}

	return dst, nil
}

func (h *htmlMinifier) appendInline(mediaType string, dst, src []byte) ([]byte, error) {
	if h.m == nil || !h.m.hasMinifier(mediaType) {
		return append(dst, src...), nil
	}
	return h.m.Append(mediaType, dst, src)
}

// Matches a "<" escaped in a JavaScript or CSS string.
var escapedLessThanRe = regexp.MustCompile(`(?i)\\(?:u003c|u\{0*3c\}|x3c|0?74|0{0,4}3c)`)

// isInlineUnsafe reports whether out, minified from the inline script or style in src, may
// be read as markup in cases where src is not.
//
// Note that it's not enough to check for tagName's closing tag: The element may
// live inside another raw-text element (e.g. <noscript>) or in foreign content (e.g. <math>),
// and "<!--<script>" changes how the closing script tag is parsed.
func isInlineUnsafe(out, src []byte, tagName string) bool {
	if bytes.IndexByte(out, '<') == -1 {
		return false
	}
	if _, _, _, found := findRawEndTag(out, 0, tagName); found {
		return true
	}
	if bytes.Contains(out, commentOpen) && !bytes.Contains(src, commentOpen) {
		return true
	}
	return escapedLessThanRe.Match(src)
}

// appendInlineGuarded delegates src to mediaType and falls back to src
// if the minified output is not safe to inline, see isInlineUnsafe.
func (h *htmlMinifier) appendInlineGuarded(mediaType string, dst, src []byte, tagName string) ([]byte, error) {
	if h.m == nil || !h.m.hasMinifier(mediaType) {
		return append(dst, src...), nil
	}
	before := len(dst)
	out, err := h.m.Append(mediaType, dst, src)
	if err != nil {
		return out, err
	}
	if isInlineUnsafe(out[before:], src, tagName) {
		return append(out[:before], src...), nil
	}
	return out, nil
}

// appendOpenTag scans an opening HTML tag starting at tagStart (with tagName already
// identified up to pos) and appends a compact version to dst, collapsing whitespace
// between attributes and around '=' while preserving attribute names and values verbatim.
// Malformed tags are copied verbatim.
func appendOpenTag(dst, src []byte, tagStart int, tagName []byte, pos int, captureType bool) (out []byte, end int, typeVal []byte, selfClosing bool, ok bool) {
	n := len(src)
	dstMark := len(dst)
	dst = append(dst, '<')
	dst = append(dst, tagName...)

	i := pos
	lastWasUnquotedVal := false

	for i < n {
		// Skip whitespace before next attribute or tag close.
		wsStart := i
		for i < n && isSpace(src[i]) {
			i++
		}
		hadSpace := i > wsStart

		if i >= n {
			return dst, n, nil, false, false
		}

		if src[i] == '>' {
			dst = append(dst, '>')
			return dst, i + 1, typeVal, false, true
		}

		if src[i] == '/' && i+1 < n && src[i+1] == '>' {
			// In HTML5, <a href=foo/> treats '/' as part of the unquoted value;
			// preserve the space before '/>' if preceded by an unquoted value.
			if lastWasUnquotedVal && hadSpace {
				dst = append(dst, ' ')
			}
			dst = append(dst, '/', '>')
			return dst, i + 2, typeVal, true, true
		}

		if src[i] == '/' || src[i] == '=' {
			// Malformed attribute syntax: leave the entire tag verbatim.
			tEnd, sc, found := scanOpenTagBounds(src, pos)
			if !found {
				return dst, n, nil, false, false
			}
			return append(dst[:dstMark], src[tagStart:tEnd]...), tEnd, typeVal, sc, true
		}

		// Attribute name.
		attrStart := i
		for i < n && !isSpace(src[i]) && src[i] != '=' && src[i] != '>' && src[i] != '/' {
			i++
		}
		attrName := src[attrStart:i]
		isType := captureType && equalFoldASCII(attrName, "type")

		dst = append(dst, ' ')
		dst = append(dst, attrName...)

		// Skip whitespace after attribute name to check for '='.
		for i < n && isSpace(src[i]) {
			i++
		}
		if i < n && src[i] == '=' {
			dst = append(dst, '=')
			i++
			for i < n && isSpace(src[i]) {
				i++
			}
			if i >= n {
				return dst, n, nil, false, false
			}
			if src[i] == '"' || src[i] == '\'' {
				quote := src[i]
				valStart := i + 1
				closeIdx := bytes.IndexByte(src[valStart:], quote)
				if closeIdx < 0 {
					return dst, n, nil, false, false
				}
				valEnd := valStart + closeIdx
				dst = append(dst, src[i:valEnd+1]...)
				if isType && typeVal == nil {
					typeVal = src[valStart:valEnd]
				}
				i = valEnd + 1
				lastWasUnquotedVal = false
			} else {
				valStart := i
				for i < n && !isSpace(src[i]) && src[i] != '>' {
					i++
				}
				dst = append(dst, src[valStart:i]...)
				if isType && typeVal == nil {
					typeVal = src[valStart:i]
				}
				lastWasUnquotedVal = true
			}
		} else {
			lastWasUnquotedVal = false
		}
	}

	return dst, n, nil, false, false
}

// scanOpenTagBounds scans from pos (after tag name) to the closing '>' of an opening tag.
func scanOpenTagBounds(src []byte, pos int) (end int, selfClosing bool, ok bool) {
	n := len(src)
	i := pos
	for i < n {
		c := src[i]
		if c == '"' || c == '\'' {
			closeIdx := bytes.IndexByte(src[i+1:], c)
			if closeIdx < 0 {
				return n, false, false
			}
			i = i + 1 + closeIdx + 1
			continue
		}
		if c == '>' {
			sc := i > pos && src[i-1] == '/'
			return i + 1, sc, true
		}
		i++
	}
	return n, false, false
}

// findTagEnd scans forward to '>' skipping quoted strings.
func findTagEnd(src []byte, pos int) (end int, found bool) {
	end, _, found = scanOpenTagBounds(src, pos)
	return end, found
}

// findHTMLCommentEnd returns the index immediately after a comment starting at start ("<!--").
func findHTMLCommentEnd(src []byte, start int) (end int, found bool) {
	n := len(src)
	pos := start + 4 // after "<!--"
	if pos >= n {
		return n, false
	}
	// HTML5 empty comment edge cases: "<!-->" and "<!--->".
	if src[pos] == '>' {
		return pos + 1, true
	}
	if src[pos] == '-' && pos+1 < n && src[pos+1] == '>' {
		return pos + 2, true
	}
	for pos < n {
		idx := bytes.Index(src[pos:], doubleDash)
		if idx < 0 {
			return n, false
		}
		p := pos + idx + 2
		// Skip runs of '-' (e.g. "---->").
		for p < n && src[p] == '-' {
			p++
		}
		if p < n && src[p] == '>' {
			return p + 1, true
		}
		// HTML5 also closes comments on "--!>".
		if p+1 < n && src[p] == '!' && src[p+1] == '>' {
			return p + 2, true
		}
		pos = p
	}
	return n, false
}

// findRawEndTag scans src[start:] for a matching HTML5 raw-text/RCDATA closing tag
// (case-insensitive "</tagName" followed by ASCII whitespace, '>', or '/').
func findRawEndTag(src []byte, start int, tagName string) (contentEnd, closeStart, closeEnd int, found bool) {
	n := len(src)
	tlen := len(tagName)
	pos := start
	for pos < n {
		idx := bytes.Index(src[pos:], closeTagPrefix)
		if idx < 0 {
			return n, n, n, false
		}
		cand := pos + idx
		afterName := cand + 2 + tlen
		if afterName <= n && equalFoldASCII(src[cand+2:afterName], tagName) {
			if afterName < n && (src[afterName] == '>' || isSpace(src[afterName]) || src[afterName] == '/') {
				gt := bytes.IndexByte(src[afterName:], '>')
				if gt < 0 {
					return n, n, n, false
				}
				return cand, cand, afterName + gt + 1, true
			}
		}
		pos = cand + 2
	}
	return n, n, n, false
}

// findMatchingPreEnd scans from immediately after an opening <pre ...> tag until
// the matching </pre> tag (tracking nested <pre> elements and skipping comments/quoted attrs).
func findMatchingPreEnd(src []byte, start int) (end int, found bool) {
	n := len(src)
	depth := 1
	i := start
	for i < n {
		idx := bytes.IndexByte(src[i:], '<')
		if idx < 0 {
			return n, false
		}
		i += idx
		if i+1 >= n {
			return n, false
		}
		// Skip HTML comments inside <pre>.
		if i+3 < n && src[i+1] == '!' && src[i+2] == '-' && src[i+3] == '-' {
			cEnd, ok := findHTMLCommentEnd(src, i)
			if !ok {
				return n, false
			}
			i = cEnd
			continue
		}
		// Closing tag: </pre ...>
		if src[i+1] == '/' {
			if i+5 < n && equalFoldASCII(src[i+2:i+5], "pre") && (isSpace(src[i+5]) || src[i+5] == '>') {
				tEnd, ok := findTagEnd(src, i+5)
				if !ok {
					return n, false
				}
				depth--
				i = tEnd
				if depth == 0 {
					return i, true
				}
				continue
			}
			if i+2 < n && isASCIIAlpha(src[i+2]) {
				tEnd, ok := findTagEnd(src, i+2)
				if ok {
					i = tEnd
					continue
				}
			}
			i++
			continue
		}
		// Opening tag: check for nested <pre> and skip attributes safely.
		if isASCIIAlpha(src[i+1]) {
			isNestedPre := i+4 < n && equalFoldASCII(src[i+1:i+4], "pre") && (isSpace(src[i+4]) || src[i+4] == '>' || src[i+4] == '/')
			tEnd, sc, ok := scanOpenTagBounds(src, i+2)
			if !ok {
				return n, false
			}
			if isNestedPre && !sc {
				depth++
			}
			i = tEnd
			continue
		}
		i++
	}
	return n, false
}

// findMatchingSVGEnd scans from immediately after an opening <svg ...> tag until
// the matching </svg> tag (handling nested <svg>, comments, CDATA, and quoted attributes).
func findMatchingSVGEnd(src []byte, start int) (end int, found bool) {
	n := len(src)
	depth := 1
	i := start
	for i < n {
		idx := bytes.IndexByte(src[i:], '<')
		if idx < 0 {
			return n, false
		}
		i += idx
		if i+1 >= n {
			return n, false
		}
		if src[i+1] == '!' {
			if i+3 < n && src[i+2] == '-' && src[i+3] == '-' {
				cEnd, ok := findHTMLCommentEnd(src, i)
				if !ok {
					return n, false
				}
				i = cEnd
				continue
			}
			if i+8 < n && bytes.Equal(src[i:i+9], cdataOpen) {
				cIdx := bytes.Index(src[i+9:], cdataClose)
				if cIdx < 0 {
					return n, false
				}
				i = i + 9 + cIdx + 3
				continue
			}
			i++
			continue
		}
		if src[i+1] == '/' {
			if i+5 < n && equalFoldASCII(src[i+2:i+5], "svg") && (isSpace(src[i+5]) || src[i+5] == '>') {
				tEnd, ok := findTagEnd(src, i+5)
				if !ok {
					return n, false
				}
				depth--
				i = tEnd
				if depth == 0 {
					return i, true
				}
				continue
			}
			if i+2 < n && isASCIIAlpha(src[i+2]) {
				tEnd, ok := findTagEnd(src, i+2)
				if ok {
					i = tEnd
					continue
				}
			}
			i++
			continue
		}
		if isASCIIAlpha(src[i+1]) {
			tagEnd := i + 2
			for tagEnd < n && !isSpace(src[tagEnd]) && src[tagEnd] != '>' && src[tagEnd] != '/' {
				tagEnd++
			}
			tName := src[i+1 : tagEnd]
			tClose, sc, ok := scanOpenTagBounds(src, tagEnd)
			if !ok {
				return n, false
			}
			if !sc {
				if equalFoldASCII(tName, "svg") {
					depth++
				} else if equalFoldASCII(tName, "script") {
					_, _, closeEnd, ok := findRawEndTag(src, tClose, "script")
					if !ok {
						return n, false
					}
					i = closeEnd
					continue
				} else if equalFoldASCII(tName, "style") {
					_, _, closeEnd, ok := findRawEndTag(src, tClose, "style")
					if !ok {
						return n, false
					}
					i = closeEnd
					continue
				}
			}
			i = tClose
			continue
		}
		i++
	}
	return n, false
}

// appendCompactDoctype collapses internal whitespace runs in a DOCTYPE declaration
// while keeping quoted strings untouched.
func appendCompactDoctype(dst, src []byte) []byte {
	n := len(src)
	i := 0
	pendingSpace := false
	for i < n {
		c := src[i]
		if c == '"' || c == '\'' {
			if pendingSpace {
				dst = append(dst, ' ')
				pendingSpace = false
			}
			closeIdx := bytes.IndexByte(src[i+1:], c)
			if closeIdx < 0 {
				return append(dst, src[i:]...)
			}
			end := i + 1 + closeIdx + 1
			dst = append(dst, src[i:end]...)
			i = end
			continue
		}
		if isSpace(c) {
			for i < n && isSpace(src[i]) {
				i++
			}
			if i < n && src[i] != '>' {
				pendingSpace = true
			}
			continue
		}
		if pendingSpace {
			dst = append(dst, ' ')
			pendingSpace = false
		}
		dst = append(dst, c)
		i++
	}
	return dst
}

// appendCleanCloseTag strips trailing whitespace before '>' in a closing tag like "</script >".
func appendCleanCloseTag(dst, raw []byte) []byte {
	// Fast path: already clean (e.g. "</script>").
	if len(raw) >= 4 && !isSpace(raw[len(raw)-2]) {
		return append(dst, raw...)
	}
	// Strip whitespace immediately before '>'.
	end := len(raw) - 1
	for end > 2 && isSpace(raw[end-1]) {
		end--
	}
	dst = append(dst, raw[:end]...)
	dst = append(dst, '>')
	return dst
}

// appendCollapsedText trims leading/trailing ASCII whitespace and collapses internal
// runs of ASCII whitespace to a single space.
func appendCollapsedText(dst, src []byte) []byte {
	n := len(src)
	i := 0
	for i < n && isSpace(src[i]) {
		i++
	}
	pendingSpace := false
	for i < n {
		if isSpace(src[i]) {
			for i < n && isSpace(src[i]) {
				i++
			}
			pendingSpace = true
			continue
		}
		if pendingSpace {
			dst = append(dst, ' ')
			pendingSpace = false
		}
		start := i
		for i < n && !isSpace(src[i]) {
			i++
		}
		dst = append(dst, src[start:i]...)
	}
	return dst
}

// classifyScriptType maps a <script type="..."> attribute value to a canonical
// media type for delegation, or "" if the script content should be left untouched.
func classifyScriptType(raw []byte) string {
	if len(raw) == 0 {
		return "text/javascript"
	}
	// Trim ASCII whitespace and strip ";..." parameters.
	s := trimSpaceBytes(raw)
	if semi := bytes.IndexByte(s, ';'); semi >= 0 {
		s = trimSpaceBytes(s[:semi])
	}
	if len(s) == 0 {
		return "text/javascript"
	}

	var buf [64]byte
	if len(s) > len(buf) {
		return ""
	}
	for i, c := range s {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		buf[i] = c
	}
	t := string(buf[:len(s)])

	switch t {
	case "text/javascript",
		"application/javascript",
		"text/ecmascript",
		"application/ecmascript",
		"module",
		"text/jscript",
		"text/livescript":
		return "text/javascript"
	case "application/json",
		"application/ld+json",
		"importmap",
		"speculationrules":
		return "application/json"
	}
	if strings.HasSuffix(t, "+json") {
		return "application/json"
	}
	return ""
}

// isBlockTag reports whether whitespace immediately adjacent to tagName's open/close
// tags can be safely dropped without altering rendered text spacing.
func isBlockTag(tagName []byte) bool {
	if len(tagName) == 0 || len(tagName) > 10 {
		return false
	}
	var buf [10]byte
	for i, c := range tagName {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		buf[i] = c
	}
	switch string(buf[:len(tagName)]) {
	case "html", "head", "body", "base", "link", "meta", "title",
		"address", "article", "aside", "blockquote", "details", "dialog",
		"div", "dl", "dt", "dd", "fieldset", "figcaption", "figure",
		"footer", "form", "h1", "h2", "h3", "h4", "h5", "h6",
		"header", "hgroup", "hr", "li", "main", "nav", "ol", "p",
		"pre", "search", "section", "summary", "ul",
		"table", "caption", "colgroup", "col", "thead", "tbody", "tfoot",
		"tr", "td", "th",
		"br", "legend", "optgroup", "option", "param", "source", "track":
		return true
	}
	return false
}

var (
	commentOpen    = []byte("<!--")
	cdataOpen      = []byte("<![CDATA[")
	cdataClose     = []byte("]]>")
	piClose        = []byte("?>")
	doubleDash     = []byte("--")
	closeTagPrefix = []byte("</")
)

// isSpace reports whether b is HTML5 ASCII whitespace.
func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func isAllSpace(b []byte) bool {
	for _, c := range b {
		if !isSpace(c) {
			return false
		}
	}
	return true
}

func trimSpaceBytes(b []byte) []byte {
	start := 0
	for start < len(b) && isSpace(b[start]) {
		start++
	}
	end := len(b)
	for end > start && isSpace(b[end-1]) {
		end--
	}
	return b[start:end]
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// endsWithTagPrefix reports whether dst ends with a literal '<' or '</' that could
// merge with following text into a tag if an intervening comment were stripped.
func endsWithTagPrefix(dst []byte) bool {
	n := len(dst)
	if n == 0 {
		return false
	}
	return dst[n-1] == '<' || (n >= 2 && dst[n-2] == '<' && dst[n-1] == '/')
}

// equalFoldASCII reports whether b equals lower (which must be all lowercase ASCII)
// under ASCII case-folding.
func equalFoldASCII(b []byte, lower string) bool {
	if len(b) != len(lower) {
		return false
	}
	for i := 0; i < len(b); i++ {
		c := b[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[i] {
			return false
		}
	}
	return true
}
