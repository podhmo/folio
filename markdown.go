package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/url"
	pathpkg "path"
	"strconv"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	gast "github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

func isMarkdownPath(p string) bool {
	switch strings.ToLower(pathpkg.Ext(p)) {
	case ".md", ".markdown":
		return true
	}
	return false
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func assetURL(generation uint64, p string) string {
	return "/assets/" + strconv.FormatUint(generation, 10) + "/" + escapePath(p)
}

func urlSuffix(u *url.URL, fragmentPrefix string) string {
	var s strings.Builder
	if u.RawQuery != "" {
		s.WriteByte('?')
		s.WriteString(u.RawQuery)
	}
	if fragment := u.EscapedFragment(); fragment != "" {
		s.WriteByte('#')
		s.WriteString(fragmentPrefix + fragment)
	}
	return s.String()
}

func localLinkTarget(from, raw string) (string, *url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || strings.HasPrefix(raw, "//") || u.Path == "" {
		return "", nil, false
	}
	base := pathpkg.Dir(from)
	if strings.HasPrefix(u.Path, "/") {
		base = "."
		u.Path = strings.TrimPrefix(u.Path, "/")
	}
	target := pathpkg.Join(base, u.Path)
	if target == "." || target == ".." || strings.HasPrefix(target, "../") || !fs.ValidPath(target) {
		return "", nil, false
	}
	return target, u, true
}

func anchorPrefix(p string) string {
	sum := sha256.Sum256([]byte(p))
	return "md-" + hex.EncodeToString(sum[:4]) + "-"
}

func markdownSlug(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsSpace(r) {
			space = b.Len() > 0
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) && r != '_' && r != '-' {
			continue
		}
		if space {
			b.WriteByte('-')
			space = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

func openInNewTab(node *gast.Link) {
	node.SetAttributeString("target", "_blank")
	node.SetAttributeString("rel", "noopener noreferrer")
}

func rewriteMarkdown(doc gast.Node, source []byte, sourcePath string, generation uint64, idx *snapshot) error {
	prefix := anchorPrefix(sourcePath)
	headingCounts := map[string]int{}
	return gast.Walk(doc, func(n gast.Node, entering bool) (gast.WalkStatus, error) {
		if !entering {
			return gast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *gast.Heading:
			base := markdownSlug(string(node.Text(source)))
			if base == "" {
				base = "heading"
			}
			id := base
			if count := headingCounts[base]; count > 0 {
				id = base + "-" + strconv.Itoa(count)
			}
			headingCounts[base]++
			node.SetAttributeString("id", prefix+id)
		case *gast.Image:
			node.SetAttributeString("loading", "lazy")
			node.SetAttributeString("decoding", "async")
			target, u, ok := localLinkTarget(sourcePath, string(node.Destination))
			if ok && idx.allowed[target] {
				node.Destination = []byte(assetURL(generation, target) + urlSuffix(u, ""))
			}
		case *gast.AutoLink:
			if node.AutoLinkType == gast.AutoLinkURL {
				if u, err := url.Parse(string(node.URL(source))); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
					node.SetAttributeString("target", "_blank")
					node.SetAttributeString("rel", "noopener noreferrer")
				}
			}
		case *gast.Link:
			destination := string(node.Destination)
			if strings.HasPrefix(destination, "#") {
				node.Destination = []byte("#" + prefix + strings.TrimPrefix(destination, "#"))
				break
			}
			target, u, ok := localLinkTarget(sourcePath, destination)
			if ok && idx.allowed[target] {
				fragmentPrefix := ""
				if isMarkdownPath(target) {
					node.SetAttributeString("class", "folio-md-link")
					fragmentPrefix = anchorPrefix(target)
				}
				node.Destination = []byte(assetURL(generation, target) + urlSuffix(u, fragmentPrefix))
				openInNewTab(node)
				break
			}
			if u, err := url.Parse(destination); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
				openInNewTab(node)
			}
		}
		return gast.WalkContinue, nil
	})
}

func renderMarkdown(source []byte, sourcePath string, generation uint64, idx *snapshot) ([]byte, error) {
	md := goldmark.New(
		goldmark.WithExtensions(
			extension.GFM,
			extension.NewFootnote(extension.WithFootnoteIDPrefix(anchorPrefix(sourcePath))),
		),
	)
	doc := md.Parser().Parse(text.NewReader(source))
	if err := rewriteMarkdown(doc, source, sourcePath, generation, idx); err != nil {
		return nil, err
	}
	var body bytes.Buffer
	if err := md.Renderer().Render(&body, source, doc); err != nil {
		return nil, err
	}
	return body.Bytes(), nil
}
