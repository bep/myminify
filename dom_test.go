package myminify_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"golang.org/x/net/html"
)

// diffHTMLDOM parses both unmin and min with golang.org/x/net/html and returns
// a non-empty description if the resulting HTML5 DOM trees diverge structurally
// (elements, attributes, verbatim text inside <pre>/<textarea>/<svg><text>,
// or normalized text content).
func diffHTMLDOM(unmin, min []byte) string {
	da, err := html.Parse(bytes.NewReader(unmin))
	if err != nil {
		return fmt.Sprintf("parse unminified error: %v", err)
	}
	db, err := html.Parse(bytes.NewReader(min))
	if err != nil {
		return fmt.Sprintf("parse minified error: %v", err)
	}
	return diffHTMLNode(da, db, false)
}

type normNode struct {
	typ       html.NodeType
	namespace string
	data      string
	attr      []html.Attribute
	node      *html.Node
}

func diffHTMLNode(a, b *html.Node, preserveWS bool) string {
	ca := normalizeHTMLChildren(a, preserveWS)
	cb := normalizeHTMLChildren(b, preserveWS)
	if len(ca) != len(cb) {
		return fmt.Sprintf("child count under <%s>: unmin=%d min=%d", a.Data, len(ca), len(cb))
	}
	for i := range ca {
		na, nb := ca[i], cb[i]
		if na.typ != nb.typ {
			return fmt.Sprintf("node type under <%s>[%d]: %v vs %v", a.Data, i, na.typ, nb.typ)
		}
		switch na.typ {
		case html.DoctypeNode:
			if !strings.EqualFold(na.data, nb.data) {
				return fmt.Sprintf("doctype name mismatch: %q vs %q", na.data, nb.data)
			}
			if !reflect.DeepEqual(na.attr, nb.attr) {
				return fmt.Sprintf("doctype attrs mismatch: %v vs %v", na.attr, nb.attr)
			}
		case html.ElementNode:
			if na.namespace != nb.namespace || na.data != nb.data {
				return fmt.Sprintf("tag mismatch: <%s:%s> vs <%s:%s>", na.namespace, na.data, nb.namespace, nb.data)
			}
			if len(na.attr) != len(nb.attr) {
				return fmt.Sprintf("attr count on <%s>: %d vs %d (%v vs %v)", na.data, len(na.attr), len(nb.attr), na.attr, nb.attr)
			}
			for j := range na.attr {
				if na.attr[j] != nb.attr[j] {
					return fmt.Sprintf("attr mismatch on <%s>: %+v vs %+v", na.data, na.attr[j], nb.attr[j])
				}
			}
			if na.data == "script" {
				if msg := diffScriptContent(na.node, nb.node); msg != "" {
					return msg
				}
				continue
			}
			if na.data == "style" {
				ta := collectText(na.node)
				tb := collectText(nb.node)
				if strings.TrimSpace(ta) == "" && strings.TrimSpace(tb) == "" {
					continue
				}
				if ta != tb {
					return fmt.Sprintf("style content mismatch: %q vs %q", truncStr(ta), truncStr(tb))
				}
				continue
			}
			childPreserve := preserveWS ||
				na.data == "pre" || na.data == "textarea" || na.data == "xmp" || na.data == "listing" ||
				(na.namespace == "svg" && (na.data == "text" || na.data == "tspan" || na.data == "textPath"))
			if msg := diffHTMLNode(na.node, nb.node, childPreserve); msg != "" {
				return msg
			}
		case html.TextNode:
			if preserveWS {
				if na.data != nb.data {
					return fmt.Sprintf("verbatim text mismatch inside <%s>: %q vs %q", a.Data, truncStr(na.data), truncStr(nb.data))
				}
			} else {
				ta := collapseHTMLSpace(na.data)
				tb := collapseHTMLSpace(nb.data)
				if ta != tb {
					return fmt.Sprintf("text mismatch inside <%s>: %q vs %q", a.Data, truncStr(ta), truncStr(tb))
				}
			}
		}
	}
	return ""
}

func diffScriptContent(a, b *html.Node) string {
	ta := collectText(a)
	tb := collectText(b)
	if isAllASCIISpaceStr(ta) && isAllASCIISpaceStr(tb) {
		return ""
	}
	if ta == tb {
		return ""
	}
	// Built-in JSON minifier minifies JSON-LD / importmap / speculationrules scripts.
	var va, vb any
	if json.Unmarshal([]byte(ta), &va) == nil && json.Unmarshal([]byte(tb), &vb) == nil && reflect.DeepEqual(va, vb) {
		return ""
	}
	return fmt.Sprintf("script content mismatch: %q vs %q", truncStr(ta), truncStr(tb))
}

func collectText(n *html.Node) string {
	var sb strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			sb.WriteString(c.Data)
		}
	}
	return sb.String()
}

// normalizeHTMLChildren strips comments, coalesces adjacent text nodes (which can
// be split by comments in the unminified input), and drops pure-ASCII-whitespace
// text nodes outside verbatim elements.
func normalizeHTMLChildren(n *html.Node, preserveWS bool) []normNode {
	var out []normNode
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.CommentNode {
			continue
		}
		if c.Type == html.TextNode {
			if len(out) > 0 && out[len(out)-1].typ == html.TextNode {
				out[len(out)-1].data += c.Data
				continue
			}
			out = append(out, normNode{typ: html.TextNode, data: c.Data, node: c})
			continue
		}
		out = append(out, normNode{
			typ:       c.Type,
			namespace: c.Namespace,
			data:      c.Data,
			attr:      c.Attr,
			node:      c,
		})
	}
	if preserveWS {
		return out
	}
	filtered := out[:0]
	for _, item := range out {
		if item.typ == html.TextNode && isAllASCIISpaceStr(item.data) {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered
}

func isHTMLASCIISpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func isAllASCIISpaceStr(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isHTMLASCIISpace(s[i]) {
			return false
		}
	}
	return true
}

func collapseHTMLSpace(s string) string {
	var sb strings.Builder
	i := 0
	n := len(s)
	for i < n && isHTMLASCIISpace(s[i]) {
		i++
	}
	pending := false
	for i < n {
		if isHTMLASCIISpace(s[i]) {
			for i < n && isHTMLASCIISpace(s[i]) {
				i++
			}
			pending = true
			continue
		}
		if pending {
			sb.WriteByte(' ')
			pending = false
		}
		start := i
		for i < n && !isHTMLASCIISpace(s[i]) {
			i++
		}
		sb.WriteString(s[start:i])
	}
	return sb.String()
}

func truncStr(s string) string {
	if len(s) > 80 {
		return s[:80] + "..."
	}
	return s
}
