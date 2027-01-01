package article

import (
	"bytes"
	"errors"
	"github.com/yuin/goldmark"
	"net/url"
	"strings"
	"unicode/utf8"
)

var (
	Invalid  = errors.New("invalid article")
	Conflict = errors.New("revision or operation conflict")
)

type Content struct {
	Title    string   `json:"title"`
	Markdown string   `json:"markdown"`
	Cover    string   `json:"cover"`
	Tags     []string `json:"tags"`
}

func (d *Content) validate(publish bool) error {
	d.Title = strings.TrimSpace(d.Title)
	if publish && (d.Title == "" || strings.TrimSpace(d.Markdown) == "") {
		return Invalid
	}
	if utf8.RuneCountInString(d.Title) > 120 || len(d.Markdown) > 1<<20 || len(d.Tags) > 5 {
		return Invalid
	}
	if d.Tags == nil {
		d.Tags = []string{}
	}
	for i, t := range d.Tags {
		t = strings.TrimSpace(t)
		if t == "" || utf8.RuneCountInString(t) > 64 {
			return Invalid
		}
		d.Tags[i] = t
	}
	if d.Cover != "" && !strings.HasPrefix(d.Cover, "/api/v1/media/") {
		u, err := url.Parse(d.Cover)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(d.Cover) > 1024 {
			return Invalid
		}
	}
	return nil
}

// Goldmark defaults suppress raw HTML and unsafe URL schemes.
func Render(markdown string) (string, error) {
	if len(markdown) > 1<<20 {
		return "", Invalid
	}
	var buf bytes.Buffer
	err := goldmark.Convert([]byte(markdown), &buf)
	return buf.String(), err
}
