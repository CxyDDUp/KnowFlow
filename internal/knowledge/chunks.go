package knowledge

import (
	"hash/fnv"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

const dimensions = 384

// Vector is a deterministic character n-gram embedding. It is deliberately
// local and versioned independently of the generative model.
func Vector(text string) []float32 {
	v := make([]float32, dimensions)
	var previous rune
	for _, r := range strings.ToLower(text) {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) {
			previous = 0
			continue
		}
		h := fnv.New32a()
		h.Write([]byte(string(r)))
		v[h.Sum32()%dimensions]++
		if previous != 0 {
			h.Write([]byte(string(previous)))
			v[h.Sum32()%dimensions] += 2
		}
		previous = r
	}
	var norm float64
	for _, x := range v {
		norm += float64(x * x)
	}
	if norm == 0 {
		v[0] = 1
		return v
	}
	scale := float32(math.Sqrt(norm))
	for i := range v {
		v[i] /= scale
	}
	return v
}

type Chunk struct {
	Article string    `json:"article_id"`
	Version int64     `json:"version"`
	Number  int       `json:"number"`
	Heading string    `json:"heading"`
	Start   int       `json:"start"`
	End     int       `json:"end"`
	Text    string    `json:"text"`
	Vector  []float32 `json:"vector,omitempty"`
}

// Start and End are byte offsets in the exact published UTF-8 Markdown.
func Split(article string, version int64, text string) []Chunk {
	chunks := []Chunk{}
	start, pos := 0, 0
	var heading, fence string
	flush := func(end int) {
		for start < end {
			next := min(end, start+2400)
			for next > start && next < end && !utf8.RuneStart(text[next]) {
				next--
			}
			part := text[start:next]
			if strings.TrimSpace(part) != "" {
				chunks = append(chunks, Chunk{article, version, len(chunks) + 1, heading, start, next, part, Vector(heading + " " + part)})
			}
			start = next
		}
	}
	for line := range strings.SplitAfterSeq(text, "\n") {
		trim := strings.TrimSpace(line)
		if fence != "" {
			pos += len(line)
			if strings.HasPrefix(trim, fence) {
				fence = ""
				flush(pos)
			}
			continue
		}
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			flush(pos)
			fence = trim[:3]
		} else if strings.HasPrefix(trim, "#") {
			flush(pos)
			heading = strings.TrimSpace(strings.TrimLeft(trim, "#"))
			if len(heading) > 512 {
				heading = string([]rune(heading)[:min(128, utf8.RuneCountInString(heading))])
			}
		} else if trim == "" || pos-start+len(line) > 2400 {
			flush(pos)
		}
		pos += len(line)
	}
	flush(len(text))
	return chunks
}
