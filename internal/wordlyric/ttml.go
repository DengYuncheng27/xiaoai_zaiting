package wordlyric

import (
	"bytes"
	"encoding/xml"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// Only text and numeric cues leave the decoder. Never forward TTML markup,
// addresses, images or styles to the browser.
type Word struct {
	At   int    `json:"at"`
	End  int    `json:"end"`
	Text string `json:"text"`
}
type Line struct {
	Word
	Words       []Word `json:"words,omitempty"`
	Translation string `json:"translation,omitempty"`
	Background  *Line  `json:"background,omitempty"`
}
type Track struct {
	Lines  []Line `json:"lines,omitempty"`
	Author string `json:"author,omitempty"`
}

var clock = regexp.MustCompile(`^(?:(?:([0-9]{1,2}):)?([0-9]{1,3}):)?([0-9]{1,5})(?:\.([0-9]{1,9}))?s?$`)
var githubName = regexp.MustCompile(`^[a-zA-Z0-9-]{1,39}$`)

func millis(value string) (int, bool) {
	if strings.HasSuffix(value, "ms") {
		n, err := strconv.Atoi(strings.TrimSuffix(value, "ms"))
		return n, err == nil && n >= 0 && n <= 24*60*60*1000
	}
	m := clock.FindStringSubmatch(value)
	if m == nil {
		return 0, false
	}
	h, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	sec, _ := strconv.Atoi(m[3])
	frac, _ := strconv.Atoi((m[4] + "000")[:3])
	t := ((h*60+min)*60+sec)*1000 + frac
	return t, t <= 24*60*60*1000 && (m[1] == "" || min < 60) && (m[2] == "" || sec < 60)
}

func attr(el xml.StartElement, k string) string {
	for _, a := range el.Attr {
		if a.Name.Local == k {
			return a.Value
		}
	}
	return ""
}
func times(el xml.StartElement) (Word, bool) {
	start, ok := millis(attr(el, "begin"))
	end, valid := millis(attr(el, "end"))
	return Word{At: start, End: end}, ok && valid && end > start
}

// A space between two spans is an English word boundary. Adjacent spans
// without a space are often syllables in the same word.
func readLine(d *xml.Decoder, el xml.StartElement, bg bool) (Line, error) {
	var out Line
	var full strings.Builder
	var gap, loseTiming bool
	for {
		token, err := d.Token()
		if err != nil {
			return Line{}, ErrUnavailable
		}
		switch v := token.(type) {
		case xml.EndElement:
			out.Text = strings.TrimSpace(full.String())
			if out.Text == "" {
				return Line{}, nil
			}
			if len(out.Words) > 0 && !loseTiming {
				out.At = out.Words[0].At
				out.End = out.Words[len(out.Words)-1].End
			} else {
				t, ok := times(el)
				if !ok {
					return Line{}, ErrUnavailable
				}
				out.At, out.End = t.At, t.End
				out.Words = nil
			}
			return out, nil
		case xml.CharData:
			if strings.TrimSpace(string(v)) != "" {
				full.Write(v)
				loseTiming = true
			} else if full.Len() != 0 && !bytes.ContainsAny(v, "\r\n\t") {
				gap = true
			}
		case xml.StartElement:
			if v.Name.Local != "span" {
				if err := d.Skip(); err != nil {
					return Line{}, ErrUnavailable
				}
				continue
			}
			role := attr(v, "role")
			if role == "x-bg" && !bg {
				backing, e := readLine(d, v, true)
				if e != nil {
					return Line{}, e
				}
				if backing.Text != "" {
					out.Background = &backing
				}
				continue
			}
			var text string
			if d.DecodeElement(&text, &v) != nil {
				return Line{}, ErrUnavailable
			}
			if role == "x-translation" && (out.Translation == "" || strings.HasPrefix(attr(v, "lang"), "zh")) {
				out.Translation = strings.TrimSpace(text)
			}
			if role != "" || text == "" {
				continue
			}
			w, ok := times(v)
			if !ok || len(out.Words) > 0 && w.At < out.Words[len(out.Words)-1].At {
				loseTiming = true
			}
			if gap {
				if n := len(out.Words); n > 0 {
					out.Words[n-1].Text += " "
				}
				full.WriteByte(' ')
				gap = false
			}
			w.Text = text
			full.WriteString(text)
			out.Words = append(out.Words, w)
		case xml.Directive:
			return Line{}, ErrUnavailable
		}
		if len(out.Words) > 512 || full.Len() > 4096 || len(out.Translation) > 4096 {
			return Line{}, ErrUnavailable
		}
	}
}

func parse(data []byte, meta, id string) (Track, error) {
	// Bound work and forbid document type declarations even inside skipped nodes.
	if len(data) > maxSize || bytes.Contains(data, []byte("<!DOCTYPE")) {
		return Track{}, ErrUnavailable
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	var out Track
	var matched, wordTimed bool
	depth, body := 0, 0
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Track{}, ErrUnavailable
		}
		switch v := token.(type) {
		case xml.StartElement:
			depth++
			if depth > 24 || depth == 1 && v.Name.Local != "tt" {
				return Track{}, ErrUnavailable
			}
			switch v.Name.Local {
			case "meta":
				name, value := attr(v, "key"), attr(v, "value")
				if name == meta && value == id && body == 0 {
					matched = true
				}
				if name == "ttmlAuthorGithubLogin" && githubName.MatchString(value) {
					out.Author = value
				}
			case "body":
				if !matched {
					return Track{}, ErrUnavailable
				}
				body = depth
			case "p":
				if body == 0 || len(out.Lines) >= 1500 {
					return Track{}, ErrUnavailable
				}
				row, e := readLine(d, v, false)
				depth--
				if e != nil {
					return Track{}, e
				}
				if row.Text == "" {
					continue
				}
				if n := len(out.Lines); n > 0 && row.At < out.Lines[n-1].At {
					return Track{}, ErrUnavailable
				}
				if len(row.Words) > 1 {
					wordTimed = true
				}
				out.Lines = append(out.Lines, row)
			}
		case xml.EndElement:
			if depth == body {
				body = 0
			}
			depth--
		case xml.Directive:
			return Track{}, ErrUnavailable
		}
	}
	if !matched || !wordTimed || depth != 0 {
		return Track{}, ErrUnavailable
	}
	return out, nil
}
