// Package fdachunk splits Markdown into Dify chunks the way the FDA chatbot Knowledge needs:
// every chunk starts with the document title, long tables are cut with their header repeated,
// and long lists (tables, "ลำดับ N —" items, Q&A) become one item per chunk so retrieval
// can find every entry. Chunks are joined with Separator for Dify's custom segmentation.
package fdachunk

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	MinLen    = 1500
	MaxLen    = 2200
	Separator = "#####"
	MaxTokens = 4000 // Dify segment limit; chunks are cut well below it
)

// Modes. Auto picks one from the content.
const (
	Auto    = "auto"
	General = "general"
	List    = "list"
	Seq     = "seq"
	QA      = "qa"
)

var (
	reHead    = regexp.MustCompile(`^(#{1,6}\s|หมวด\s|ส่วนที่\s|มาตรา\s|ข้อ\s*[๐-๙0-9]+|บทที่\s|[๐-๙0-9]+\.\s|\*\*[^*]{2,80}\*\*\s*$)`)
	reRow     = regexp.MustCompile(`^\s*\|.*\|\s*$`)
	reSep     = regexp.MustCompile(`^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?\s*$`)
	reFront   = regexp.MustCompile(`(?s)^---\n(.*?)\n---\n?`)
	reFmTitle = regexp.MustCompile(`(?m)^title\s*:\s*["']?(.+?)["']?\s*$`)
	reH1      = regexp.MustCompile(`(?m)^#\s+(.+)$`)
	reSeqItem = regexp.MustCompile(`^ลำดับ(?:ที่)?\s*[๐-๙0-9]+\s*[—–-]`)
	reQAItem  = regexp.MustCompile(`^(?:ถาม|คำถาม|Q)\s*[:：.]`)
)

func rlen(s string) int { return utf8.RuneCountInString(s) }

type Result struct {
	Title  string
	Mode   string
	Chunks []string
	Text   string // chunks joined with "\n#####\n", ready for create/update-by-text
}

// Parse strips YAML front matter and finds the title (front matter, first H1, then file name).
func Parse(text, fileName string) (title, body string) {
	t := strings.TrimPrefix(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\uFEFF")
	if m := reFront.FindStringSubmatch(t); m != nil {
		if tm := reFmTitle.FindStringSubmatch(m[1]); tm != nil {
			title = strings.TrimSpace(tm[1])
		}
		t = t[len(m[0]):]
	}
	if title == "" {
		if h := reH1.FindStringSubmatch(t); h != nil {
			title = strings.TrimSpace(h[1])
		}
	}
	if title == "" {
		title = fileName
		if i := strings.LastIndex(title, "."); i > 0 {
			title = title[:i]
		}
		if title == "" {
			title = "เอกสาร"
		}
	}
	return title, strings.TrimSpace(t)
}

type table struct {
	start, end int
	header     []string
	rows       []string
}

func tables(lines []string) []table {
	var out []table
	for i := 0; i < len(lines)-1; i++ {
		if reRow.MatchString(lines[i]) && reSep.MatchString(lines[i+1]) {
			j := i + 2
			var rows []string
			for j < len(lines) && reRow.MatchString(lines[j]) {
				rows = append(rows, lines[j])
				j++
			}
			out = append(out, table{i, j, []string{lines[i], lines[i+1]}, rows})
			i = j - 1
		}
	}
	return out
}

func countStarts(body string, re *regexp.Regexp) int {
	n := 0
	for _, l := range strings.Split(body, "\n")[1:] {
		if re.MatchString(l) {
			n++
		}
	}
	return n
}

// Detect picks the split mode for a document body.
func Detect(body string) string {
	big := 0
	for _, t := range tables(strings.Split(body, "\n")) {
		big = max(big, len(t.rows))
	}
	switch {
	case big >= 40:
		return List
	case countStarts(body, reSeqItem) >= 15:
		return Seq
	case countStarts(body, reQAItem) >= 8:
		return QA
	}
	return General
}

func general(body string) []string {
	lines := strings.Split(body, "\n")
	var chunks, cur []string
	var tHead []string
	n := 0
	flush := func() {
		if s := strings.TrimSpace(strings.Join(cur, "\n")); s != "" {
			chunks = append(chunks, s)
		}
		cur, n = nil, 0
	}
	addHead := func(l string) {
		if tHead != nil && reRow.MatchString(l) && !reSep.MatchString(l) && l != tHead[0] {
			cur = append(cur, tHead...)
			n += rlen(strings.Join(tHead, "\n"))
		}
	}
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if reRow.MatchString(l) && i+1 < len(lines) && reSep.MatchString(lines[i+1]) {
			tHead = []string{l, lines[i+1]}
		} else if !reRow.MatchString(l) && !reSep.MatchString(l) {
			tHead = nil
		}
		for rlen(l) > MaxLen { // one very long line: cut at a space
			r := []rune(l)
			cut := MaxLen
			if k := strings.LastIndex(string(r[:MaxLen]), " "); k > 0 && rlen(string(r[:MaxLen])[:k]) >= MaxLen/2 {
				cut = rlen(string(r[:MaxLen])[:k])
			}
			if n > 0 {
				flush()
			}
			chunks = append(chunks, strings.TrimSpace(string(r[:cut])))
			l = string(r[cut:])
		}
		ll := rlen(l)
		if n >= MinLen && (reHead.MatchString(l) || n+ll > MaxLen) {
			flush()
			addHead(l)
		} else if n+ll > MaxLen && n > 0 {
			flush()
			addHead(l)
		}
		cur = append(cur, l)
		n += ll + 1
	}
	flush()
	return chunks
}

func cells(l string) []string {
	s := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(l), "|"), "|")
	parts := strings.Split(s, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func list(body string) []string {
	lines := strings.Split(body, "\n")
	ts := tables(lines)
	if len(ts) == 0 {
		return general(body)
	}
	tb := ts[0]
	for _, t := range ts {
		if len(t.rows) > len(tb.rows) {
			tb = t
		}
	}
	hdr := cells(tb.header[0])
	for i := range hdr {
		hdr[i] = strings.ReplaceAll(hdr[i], "**", "")
	}
	caption := ""
	for k := tb.start - 1; k >= 0 && k >= tb.start-6; k-- {
		if s := strings.TrimSpace(lines[k]); s != "" {
			caption = strings.ReplaceAll(strings.TrimLeft(s, "# "), "**", "")
			break
		}
	}
	var out []string
	if b := strings.TrimSpace(strings.Join(lines[:tb.start], "\n")); b != "" {
		out = append(out, general(b)...)
	}
	for i, r := range tb.rows {
		c := cells(r)
		var parts []string
		for k, h := range hdr {
			if k < len(c) && c[k] != "" && c[k] != "-" {
				if h == "" {
					h = fmt.Sprintf("คอลัมน์ %d", k+1)
				}
				parts = append(parts, h+": "+c[k])
			}
		}
		if len(parts) == 0 {
			continue
		}
		p := strings.Join(parts, "\n")
		if caption != "" {
			p = fmt.Sprintf("%s — แถวที่ %d\n%s", caption, i+1, p)
		}
		out = append(out, p)
	}
	if a := strings.TrimSpace(strings.Join(lines[tb.end:], "\n")); a != "" {
		out = append(out, general(a)...)
	}
	return out
}

func splitBefore(body string, re *regexp.Regexp) []string {
	var parts []string
	var cur []string
	for i, l := range strings.Split(body, "\n") {
		if i > 0 && re.MatchString(l) {
			parts = append(parts, strings.Join(cur, "\n"))
			cur = nil
		}
		cur = append(cur, l)
	}
	parts = append(parts, strings.Join(cur, "\n"))
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if rlen(p) > MaxLen {
			out = append(out, general(p)...)
		} else {
			out = append(out, p)
		}
	}
	return out
}

// Build splits a document. mode "" or Auto detects it.
func Build(text, fileName, mode string) Result {
	title, body := Parse(text, fileName)
	if mode == "" || mode == Auto {
		mode = Detect(body)
	}
	var raw []string
	switch mode {
	case List:
		raw = list(body)
	case Seq:
		raw = splitBefore(body, reSeqItem)
	case QA:
		raw = splitBefore(body, reQAItem)
	default:
		mode = General
		raw = general(body)
	}
	chunks := make([]string, len(raw))
	for i, c := range raw {
		chunks[i] = fmt.Sprintf("【เอกสาร: %s】 (ส่วนต่อ %d/%d)\n%s", title, i+1, len(raw), strings.ReplaceAll(c, Separator, "# # #"))
	}
	return Result{Title: title, Mode: mode, Chunks: chunks, Text: strings.Join(chunks, "\n"+Separator+"\n")}
}
