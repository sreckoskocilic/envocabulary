package inventory

import (
	"regexp"
	"strings"
)

var (
	varNameRe     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	definedNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
)

func IsPlainDefinition(line string) bool {
	if line == "" || isBlank(line[0]) {
		return false
	}
	it, ok := parseLine(line, 0)
	if !ok {
		return false
	}
	switch it.Kind {
	case KindExport, KindAssign, KindAlias:
		return runsNothing(line) && onlyDefines(line)
	case KindFunction, KindSource:
	}
	return false
}

type Definition struct {
	Prefix string
	Words  []Word
}

type Word struct {
	Text       string
	Start, End int
}

func (w Word) Name() string {
	name, _, _ := strings.Cut(w.Text, "=")
	return name
}

// HOME and IFS change how other lines expand without being named there.
var implicitNames = map[string]bool{"HOME": true, "IFS": true}

func onlyDefines(line string) bool {
	_, ok := ParseDefinition(line)
	return ok
}

func ParseDefinition(line string) (Definition, bool) {
	words := splitWords(line)
	var d Definition
	if len(words) > 0 && (words[0].Text == "export" || words[0].Text == "alias") {
		d.Prefix = words[0].Text
		words = words[1:]
		for d.Prefix == "alias" && len(words) > 0 && strings.HasPrefix(words[0].Text, "-") {
			d.Prefix += " " + words[0].Text
			words = words[1:]
		}
	}
	if len(words) == 0 {
		return Definition{}, false
	}
	for _, w := range words {
		name, _, ok := strings.Cut(w.Text, "=")
		if !ok || implicitNames[name] || !definedNameRe.MatchString(name) {
			return Definition{}, false
		}
		if !strings.HasPrefix(d.Prefix, "alias") && !varNameRe.MatchString(name) {
			return Definition{}, false
		}
	}
	d.Words = words
	return d, true
}

func splitWords(line string) []Word {
	var out []Word
	depth, start := 0, -1
	for i := 0; i < len(line); i++ {
		c := line[i]
		if isBlank(c) && depth == 0 {
			if start >= 0 {
				out = append(out, Word{Text: line[start:i], Start: start, End: i})
			}
			start = -1
			continue
		}
		if start < 0 {
			if c == '#' {
				return out
			}
			start = i
		}
		switch c {
		case '\'', '"':
			i = closingQuote(line, i)
		case '\\':
			i++
		case '(':
			depth++
		case ')':
			depth--
		}
	}
	if start >= 0 {
		out = append(out, Word{Text: line[start:], Start: start, End: len(line)})
	}
	return out
}

func closingQuote(line string, open int) int {
	for i := open + 1; i < len(line); i++ {
		switch {
		case line[i] == '\\' && line[open] == '"':
			i++
		case line[i] == line[open]:
			return i
		}
	}
	return len(line)
}

type plainScan struct {
	quote  byte
	braces int
}

func runsNothing(line string) bool {
	var s plainScan
	for i := 0; i < len(line); i++ {
		var ok, done bool
		i, ok, done = s.step(line, i)
		if !ok {
			return false
		}
		if done {
			break
		}
	}
	return s.quote == 0 && s.braces == 0
}

func (s *plainScan) step(line string, i int) (next int, ok, done bool) {
	c := line[i]
	if s.quote == '\'' {
		if c == '\'' {
			s.quote = 0
		}
		return i, true, false
	}
	switch {
	case c == '\\':
		return i + 1, i < len(line)-1, false
	case c == '`':
		return i, false, false
	case c == '$':
		return s.dollar(line, i)
	case c == '}' && s.braces > 0:
		s.braces--
	case (c == '=' || c == '?') && s.braces > 0:
		return i, false, false
	case s.quote == '"':
		if c == '"' {
			s.quote = 0
		}
	default:
		return s.unquoted(line, i)
	}
	return i, true, false
}

func (s *plainScan) dollar(line string, i int) (next int, ok, done bool) {
	if i+1 < len(line) {
		switch line[i+1] {
		case '(', '[', '\'':
			return i, false, false
		case '{':
			s.braces++
			return i + 1, true, false
		}
	}
	return i, true, false
}

func (s *plainScan) unquoted(line string, i int) (next int, ok, done bool) {
	switch c := line[i]; {
	case c == '\'' || c == '"':
		s.quote = c
	case c == '#' && i > 0 && isBlank(line[i-1]):
		return i, true, true
	case strings.IndexByte(";&|<>{}", c) >= 0:
		return i, false, false
	}
	return i, true, false
}

func Mentions(line, name string) bool {
	for i := 0; ; {
		j := strings.Index(line[i:], name)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(name)
		if (start == 0 || !isNameByte(line[start-1])) && (end == len(line) || !isNameByte(line[end])) {
			return true
		}
		i = start + 1
	}
}

func isNameByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}
