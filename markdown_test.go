package main

import (
	"strings"
	"testing"
)

func TestRenderMarkdown(t *testing.T) {
	idx := &snapshot{allowed: map[string]bool{
		"docs/guide.md":        true,
		"docs/next.md":         true,
		"docs/img/a image.png": true,
	}}
	source := `# Title

[next](next.md#part) [root](/docs/next.md) ![img](<img/a image.png>) [fragment](#title) [external](https://example.com)
https://example.com/auto

note[^1]

[^1]: footnote

- [x] task
- [ ] open

| name | value |
| ---- | ----- |
| a    | 1     |

<script>alert(1)</script>
<img src=x onerror=alert(1)>
[bad](javascript:alert(1))
`
	html, err := renderMarkdown([]byte(source), "docs/guide.md", 7, idx)
	if err != nil {
		t.Fatal(err)
	}
	out := string(html)
	for _, want := range []string{
		`<h1 id="md-07fdd026-title">Title</h1>`,
		`href="/assets/7/docs/next.md#md-f6ea32bf-part"`,
		`href="/assets/7/docs/next.md"`,
		`class="folio-md-link"`,
		`src="/assets/7/docs/img/a%20image.png"`,
		`loading="lazy"`,
		`href="#md-07fdd026-title"`,
		`href="https://example.com" target="_blank" rel="noopener noreferrer"`,
		`href="https://example.com/auto" target="_blank" rel="noopener noreferrer"`,
		`id="md-07fdd026-fnref:1"`,
		`href="#md-07fdd026-fn:1"`,
		`type="checkbox"`,
		`<table>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"<script>", `href="javascript:`, "alert(1)</script>", "onerror="} {
		if strings.Contains(out, unwanted) {
			t.Errorf("unsafe output %q in\n%s", unwanted, out)
		}
	}
}

func TestRenderMarkdownScopesHeadingIDs(t *testing.T) {
	idx := &snapshot{allowed: map[string]bool{"a.md": true, "b.md": true}}
	a, err := renderMarkdown([]byte("# Same\n\n## Same\n\n## 対象!\n"), "a.md", 1, idx)
	if err != nil {
		t.Fatal(err)
	}
	b, err := renderMarkdown([]byte("# Same\n"), "b.md", 1, idx)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`id="md-fecccc97-same"`, `id="md-fecccc97-same-1"`, `id="md-fecccc97-対象"`} {
		if !strings.Contains(string(a), want) {
			t.Errorf("missing %q in\n%s", want, a)
		}
	}
	if strings.Contains(string(a), string(b)) || strings.TrimSpace(string(a)) == strings.TrimSpace(string(b)) {
		t.Fatalf("heading IDs are not scoped:\n%s\n%s", a, b)
	}
}
