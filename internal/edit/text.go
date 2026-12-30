package edit

import (
	"regexp"
	"strings"
)

// The planner styles text as <tag>{text}, and styles can be nested.
var openTag = regexp.MustCompile(`^<[a-z]+(\([0-9, ]*\))?>\{`)

type line struct{ plain, open string } // open is the tags around the line, such as "<red>{<b>{"

// split takes styled text apart. A line with several styles keeps the first.
func split(s string) []line {
	var out []line
	var tags []string
	var cur strings.Builder
	open := ""
	flush := func() {
		out = append(out, line{cur.String(), open})
		cur.Reset()
		open = ""
	}
	for i := 0; i < len(s); {
		if t := openTag.FindString(s[i:]); t != "" {
			tags = append(tags, t)
			i += len(t)
			continue
		}
		switch c := s[i]; {
		case c == '}' && len(tags) > 0:
			tags = tags[:len(tags)-1]
		case c == '\n':
			flush()
		default:
			if cur.Len() == 0 {
				open = strings.Join(tags, "")
			}
			cur.WriteByte(c)
		}
		i++
	}
	flush()
	return out
}

func plain(s string) string {
	var lines []string
	for _, l := range split(s) {
		lines = append(lines, l.plain)
	}
	return strings.TrimRight(strings.Join(lines, "\n"), " \t\n")
}

func wrap(open, text string) string {
	if text == "" {
		return ""
	}
	return open + text + strings.Repeat("}", strings.Count(open, "{"))
}

// restyle gives edited text the styles of the original: lines that are still there
// keep theirs, and lines edited in place take over the style of the old line.
func restyle(original, text string) string {
	if text == plain(original) {
		return original
	}
	old := split(strings.TrimRight(original, " \t\n"))
	byText := map[string]string{}
	for _, l := range old {
		byText[l.plain] = l.open
	}
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		open, ok := byText[l]
		if !ok && (i == 0 || len(lines) == len(old)) && i < len(old) {
			open = old[i].open
		}
		lines[i] = wrap(open, l)
	}
	return strings.Join(lines, "\n")
}

// title makes the first n lines bold, with an optional colour tag.
func title(text string, n int, colour string) string {
	open := "<b>{"
	if colour != "" {
		open = colour + "{" + open
	}
	lines := strings.Split(text, "\n")
	for i := range lines {
		if i < n && lines[i] != "" {
			lines[i] = wrap(open, lines[i])
		}
	}
	return strings.Join(lines, "\n")
}
