package article

import (
	"strings"
	"testing"
)

func TestLimitsAndRendering(t *testing.T) {
	d := Content{Title: " " + strings.Repeat("文", 120) + " ", Markdown: strings.Repeat("a", 1<<20)}
	if d.validate(true) != nil {
		t.Fatal("valid boundary")
	}
	d.Markdown += "b"
	if d.validate(true) == nil {
		t.Fatal("oversize")
	}
	d = Content{}
	if d.validate(false) != nil || d.validate(true) == nil {
		t.Fatal("incomplete draft")
	}
	html, err := Render("**ok**\n\n<script>alert('x')</script>\n\n[x](javascript:alert(0))\n\n![x](data:text/html,attack)")
	if err != nil || !strings.Contains(html, "<strong>ok</strong>") || strings.Contains(html, "<script") || strings.Contains(html, "javascript:") || strings.Contains(html, "data:text") {
		t.Fatal(html, err)
	}
}
