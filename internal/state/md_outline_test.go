package state

import "testing"

func TestIsMarkdownFile(t *testing.T) {
	for _, p := range []string{"README.md", "docs/guide.MD", "spec.markdown", "page.mdx", "note.mkd"} {
		if !IsMarkdownFile(p) {
			t.Fatalf("expected %q to be detected as markdown", p)
		}
	}
	for _, p := range []string{"main.go", "app.tsx", "notes.txt", ""} {
		if IsMarkdownFile(p) {
			t.Fatalf("expected %q NOT to be detected as markdown", p)
		}
	}
}

func TestParseMarkdownOutline(t *testing.T) {
	src := `Title Heading
=============

Intro paragraph.

## **快速开始** (` + "`omni`" + `) ###

` + "```bash\n# This is a bash comment, NOT a heading\n## Also not a heading\n```" + `

### [详细文档](https://example.com)

Sub Section
-----------

~~~~markdown
# Inside tilde fence
~~~~

#### 末尾章节`

	got := ParseMarkdownOutline(src)
	want := []struct {
		level int
		title string
		line  int
	}{
		{1, "Title Heading", 1},
		{2, "快速开始 (omni)", 6},
		{3, "详细文档", 13},
		{2, "Sub Section", 15},
		{4, "末尾章节", 22},
	}
	if len(got) != len(want) {
		t.Fatalf("outline count mismatch: got %d (%+v), want %d", len(got), got, len(want))
	}
	for i, w := range want {
		if got[i].Level != w.level || got[i].Title != w.title || got[i].Line != w.line || got[i].Ordinal != i {
			t.Fatalf("heading[%d] got %+v, want level=%d title=%q line=%d ordinal=%d",
				i, got[i], w.level, w.title, w.line, i)
		}
	}
}
