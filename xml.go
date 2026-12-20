package myminify

import "bytes"

// XMLOptions configures the built-in XML and SVG minifiers.
type XMLOptions struct {
	// KeepComments preserves XML comments instead of stripping them.
	KeepComments bool
}

// XMLMinifier is a fast, conservative streaming minifier for XML and SVG.
//
// It strips comments, drops inter-tag whitespace outside whitespace-preserving
// contexts (xml:space="preserve", and SVG <text>/<tspan>/<textPath>/<pre>),
// cleans up inter-attribute whitespace, preserves CDATA/PIs/DOCTYPEs verbatim,
// and in SVG mode delegates inline <style> and <script> blocks to the parent M
// registry when present. It never rewrites tag/attribute names, attribute values,
// or SVG path geometry.
type XMLMinifier struct {
	m    *M
	opts XMLOptions
	svg  bool
}

// NewXMLMinifier creates a new standalone XMLMinifier.
func NewXMLMinifier(opts XMLOptions) *XMLMinifier {
	return &XMLMinifier{opts: opts}
}

// NewSVGMinifier creates a new standalone SVG minifier (XML-based).
// When registered in Options.Formats passed to New, it automatically delegates
// inline <style> and <script> blocks to the enclosing M instance.
func NewSVGMinifier(opts XMLOptions) *XMLMinifier {
	return &XMLMinifier{opts: opts, svg: true}
}

func (x *XMLMinifier) withParent(m *M) Minifier {
	return &XMLMinifier{m: m, opts: x.opts, svg: x.svg}
}

// Append minifies XML or SVG src and appends the result to dst.
func (x *XMLMinifier) Append(dst, src []byte) ([]byte, error) {
	n := len(src)
	i := 0

	// Track xml:space="preserve" and SVG text element nesting without heap allocations
	// for typical depths (<= 32).
	var preserveBuf [32]bool
	preserveStack := preserveBuf[:0]
	prevWasOpen := false

	for i < n {
		c := src[i]

		// Text content outside tags.
		if c != '<' {
			start := i
			if idx := bytes.IndexByte(src[i:], '<'); idx >= 0 {
				i += idx
			} else {
				i = n
			}
			text := src[start:i]

			preserve := len(preserveStack) > 0 && preserveStack[len(preserveStack)-1]
			if preserve {
				dst = append(dst, text...)
				prevWasOpen = false
				continue
			}

			if isAllSpace(text) {
				// Drop pure-whitespace inter-tag text without changing prevWasOpen.
				continue
			}

			if prevWasOpen {
				text = trimLeftSpace(text)
			}
			if i+1 < n && src[i] == '<' && src[i+1] == '/' {
				text = trimRightSpace(text)
			}
			dst = append(dst, text...)
			prevWasOpen = false
			continue
		}

		// src[i] == '<'
		if i+1 >= n {
			dst = append(dst, '<')
			break
		}

		next := src[i+1]

		// 1. Declarations, comments, CDATA: <! ... >
		if next == '!' {
			// Comment: <!-- ... -->
			if i+3 < n && src[i+2] == '-' && src[i+3] == '-' {
				endIdx := bytes.Index(src[i+4:], xmlCommentClose)
				if endIdx < 0 {
					dst = append(dst, src[i:]...)
					break
				}
				endPos := i + 4 + endIdx + 3
				if x.opts.KeepComments || (len(dst) > 0 && dst[len(dst)-1] == '<') {
					dst = append(dst, src[i:endPos]...)
				}
				i = endPos
				continue
			}

			// CDATA: <![CDATA[ ... ]]>
			if i+8 < n && bytes.Equal(src[i:i+9], cdataOpen) {
				endIdx := bytes.Index(src[i+9:], cdataClose)
				if endIdx < 0 {
					dst = append(dst, src[i:]...)
					break
				}
				endPos := i + 9 + endIdx + 3
				dst = append(dst, src[i:endPos]...)
				prevWasOpen = false
				i = endPos
				continue
			}

			// DOCTYPE (may contain internal subset "[ ... ]"): <!DOCTYPE ...>
			if i+8 < n && equalFoldASCII(src[i+2:i+9], "doctype") && (i+9 >= n || isSpace(src[i+9]) || src[i+9] == '>' || src[i+9] == '[') {
				endPos, found := findXMLDoctypeEnd(src, i+9)
				if !found {
					dst = append(dst, src[i:]...)
					break
				}
				dst = append(dst, src[i:endPos]...)
				prevWasOpen = false
				i = endPos
				continue
			}

			// Other declaration (e.g. <!ENTITY ...>): preserve verbatim.
			endPos, found := findTagEnd(src, i+2)
			if !found {
				dst = append(dst, src[i:]...)
				break
			}
			dst = append(dst, src[i:endPos]...)
			prevWasOpen = false
			i = endPos
			continue
		}

		// 2. Processing instruction: <? ... ?>
		if next == '?' {
			endIdx := bytes.Index(src[i+2:], piClose)
			if endIdx < 0 {
				dst = append(dst, src[i:]...)
				break
			}
			endPos := i + 2 + endIdx + 2
			dst = append(dst, src[i:endPos]...)
			prevWasOpen = false
			i = endPos
			continue
		}

		// 3. Closing tag: </tagName ...>
		if next == '/' {
			if i+2 >= n || !isXMLNameStart(src[i+2]) {
				dst = append(dst, '<')
				prevWasOpen = false
				i++
				continue
			}
			tagNameStart := i + 2
			j := tagNameStart + 1
			for j < n && !isSpace(src[j]) && src[j] != '>' {
				j++
			}
			tagName := src[tagNameStart:j]

			k := j
			for k < n && isSpace(src[k]) {
				k++
			}

			if k < n && src[k] == '>' {
				dst = append(dst, '<', '/')
				dst = append(dst, tagName...)
				dst = append(dst, '>')
				i = k + 1
			} else {
				endPos, found := findTagEnd(src, j)
				if !found {
					dst = append(dst, src[i:]...)
					break
				}
				dst = append(dst, src[i:endPos]...)
				i = endPos
			}

			if len(preserveStack) > 0 {
				preserveStack = preserveStack[:len(preserveStack)-1]
			}
			prevWasOpen = false
			continue
		}

		// 4. Opening tag: <tagName ...>
		if !isXMLNameStart(next) {
			dst = append(dst, '<')
			prevWasOpen = false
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

		isSVGScript := x.svg && bytes.Equal(tagName, svgScriptTag)
		isSVGStyle := x.svg && !isSVGScript && bytes.Equal(tagName, svgStyleTag)

		dstMark := len(dst)
		var xmlSpaceVal, scriptType []byte
		var selfClosing, ok bool
		var tagEnd int
		dst, tagEnd, xmlSpaceVal, scriptType, selfClosing, ok = appendXMLOpenTag(dst, src, tagStart, tagName, j, isSVGScript)
		if !ok {
			dst = append(dst[:dstMark], src[tagStart:]...)
			break
		}

		i = tagEnd

		if selfClosing {
			prevWasOpen = false
			continue
		}

		// Delegate SVG <style> and <script> blocks when parent M has a minifier.
		if isSVGStyle {
			contentEnd, closeStart, closeEnd, found := findRawEndTag(src, i, "style")
			if !found {
				dst = append(dst, src[i:]...)
				break
			}
			var err error
			dst, err = x.appendSVGInline(dst, src[i:contentEnd], "text/css", "style")
			if err != nil {
				return dst, err
			}
			dst = appendCleanCloseTag(dst, src[closeStart:closeEnd])
			i = closeEnd
			prevWasOpen = false
			continue
		}

		if isSVGScript {
			contentEnd, closeStart, closeEnd, found := findRawEndTag(src, i, "script")
			if !found {
				dst = append(dst, src[i:]...)
				break
			}
			mt := classifyScriptType(scriptType)
			if mt != "" {
				var err error
				dst, err = x.appendSVGInline(dst, src[i:contentEnd], mt, "script")
				if err != nil {
					return dst, err
				}
			} else {
				dst = append(dst, src[i:contentEnd]...)
			}
			dst = appendCleanCloseTag(dst, src[closeStart:closeEnd])
			i = closeEnd
			prevWasOpen = false
			continue
		}

		preserve := len(preserveStack) > 0 && preserveStack[len(preserveStack)-1]
		switch {
		case bytes.Equal(xmlSpaceVal, xmlSpacePreserve):
			preserve = true
		case bytes.Equal(xmlSpaceVal, xmlSpaceDefault):
			preserve = false
		case x.svg && isSVGPreserveTag(tagName):
			preserve = true
		}
		preserveStack = append(preserveStack, preserve)
		prevWasOpen = true
	}

	return dst, nil
}

// appendSVGInline delegates an SVG <style> or <script> body to the parent M registry,
// preserving CDATA wrappers when present and guarding against closing-sequence breakouts.
func (x *XMLMinifier) appendSVGInline(dst, content []byte, mediaType, tagName string) ([]byte, error) {
	if isAllSpace(content) {
		return dst, nil
	}
	if x.m == nil || !x.m.hasMinifier(mediaType) {
		return append(dst, content...), nil
	}

	trimmed := trimSpaceBytes(content)
	if len(trimmed) >= 12 && bytes.HasPrefix(trimmed, cdataOpen) && bytes.HasSuffix(trimmed, cdataClose) {
		inner := trimmed[9 : len(trimmed)-3]
		// Ensure this is a single CDATA section (no nested "]]>" before the end).
		if !bytes.Contains(inner, cdataClose) {
			if isAllSpace(inner) {
				return dst, nil
			}
			dst = append(dst, cdataOpen...)
			before := len(dst)
			out, err := x.m.Append(mediaType, dst, inner)
			if err != nil {
				return out, err
			}
			if bytes.Contains(out[before:], cdataClose) {
				out = append(out[:before], inner...)
			}
			return append(out, cdataClose...), nil
		}
	}

	before := len(dst)
	out, err := x.m.Append(mediaType, dst, content)
	if err != nil {
		return out, err
	}
	if _, _, _, hasBreakout := findRawEndTag(out[before:], 0, tagName); hasBreakout {
		return append(out[:before], content...), nil
	}
	return out, nil
}

// appendXMLOpenTag scans an opening XML/SVG tag starting at tagStart (with tagName
// already identified up to pos), compacting inter-attribute whitespace while
// preserving names and values verbatim. Malformed tags are copied verbatim.
func appendXMLOpenTag(dst, src []byte, tagStart int, tagName []byte, pos int, captureType bool) (out []byte, end int, xmlSpaceVal, typeVal []byte, selfClosing, ok bool) {
	n := len(src)
	dstMark := len(dst)
	dst = append(dst, '<')
	dst = append(dst, tagName...)

	i := pos
	lastWasUnquotedVal := false

	for i < n {
		wsStart := i
		for i < n && isSpace(src[i]) {
			i++
		}
		hadSpace := i > wsStart

		if i >= n {
			return dst, n, nil, nil, false, false
		}

		if src[i] == '>' {
			dst = append(dst, '>')
			return dst, i + 1, xmlSpaceVal, typeVal, false, true
		}

		if src[i] == '/' && i+1 < n && src[i+1] == '>' {
			if lastWasUnquotedVal && hadSpace {
				dst = append(dst, ' ')
			}
			dst = append(dst, '/', '>')
			return dst, i + 2, xmlSpaceVal, typeVal, true, true
		}

		if src[i] == '/' || src[i] == '=' {
			// Malformed attribute syntax: leave the entire tag verbatim.
			tEnd, sc, found := scanOpenTagBounds(src, pos)
			if !found {
				return dst, n, nil, nil, false, false
			}
			return append(dst[:dstMark], src[tagStart:tEnd]...), tEnd, xmlSpaceVal, typeVal, sc, true
		}

		attrStart := i
		for i < n && !isSpace(src[i]) && src[i] != '=' && src[i] != '>' && src[i] != '/' {
			i++
		}
		attrName := src[attrStart:i]
		isXMLSpace := bytes.Equal(attrName, xmlSpaceAttr)
		isType := captureType && bytes.Equal(attrName, xmlTypeAttr)

		dst = append(dst, ' ')
		dst = append(dst, attrName...)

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
				return dst, n, nil, nil, false, false
			}
			if src[i] == '"' || src[i] == '\'' {
				quote := src[i]
				valStart := i + 1
				closeIdx := bytes.IndexByte(src[valStart:], quote)
				if closeIdx < 0 {
					return dst, n, nil, nil, false, false
				}
				valEnd := valStart + closeIdx
				dst = append(dst, src[i:valEnd+1]...)
				if isXMLSpace {
					xmlSpaceVal = src[valStart:valEnd]
				} else if isType && typeVal == nil {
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
				if isXMLSpace {
					xmlSpaceVal = src[valStart:i]
				} else if isType && typeVal == nil {
					typeVal = src[valStart:i]
				}
				lastWasUnquotedVal = true
			}
		} else {
			lastWasUnquotedVal = false
		}
	}

	return dst, n, nil, nil, false, false
}

// findXMLDoctypeEnd scans to the closing '>' of an XML DOCTYPE, handling quoted
// strings and optional "[ ... ]" internal DTD subsets.
func findXMLDoctypeEnd(src []byte, pos int) (end int, found bool) {
	n := len(src)
	i := pos
	brackets := 0
	for i < n {
		c := src[i]
		if c == '"' || c == '\'' {
			closeIdx := bytes.IndexByte(src[i+1:], c)
			if closeIdx < 0 {
				return n, false
			}
			i = i + 1 + closeIdx + 1
			continue
		}
		if c == '[' {
			brackets++
		} else if c == ']' && brackets > 0 {
			brackets--
		} else if c == '>' && brackets == 0 {
			return i + 1, true
		}
		i++
	}
	return n, false
}

func isSVGPreserveTag(tagName []byte) bool {
	switch string(tagName) {
	case "text", "tspan", "textPath", "pre":
		return true
	}
	return false
}

func isXMLNameStart(b byte) bool {
	return isASCIIAlpha(b) || b == '_' || b == ':' || b >= 0x80
}

func trimLeftSpace(b []byte) []byte {
	i := 0
	for i < len(b) && isSpace(b[i]) {
		i++
	}
	return b[i:]
}

func trimRightSpace(b []byte) []byte {
	end := len(b)
	for end > 0 && isSpace(b[end-1]) {
		end--
	}
	return b[:end]
}

var (
	xmlCommentClose  = []byte("-->")
	xmlSpaceAttr     = []byte("xml:space")
	xmlSpacePreserve = []byte("preserve")
	xmlSpaceDefault  = []byte("default")
	xmlTypeAttr      = []byte("type")
	svgScriptTag     = []byte("script")
	svgStyleTag      = []byte("style")
)
