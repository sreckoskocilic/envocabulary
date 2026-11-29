package inventory

import "strings"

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
		return runsNothing(line)
	case KindFunction, KindSource:
	}
	return false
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
	case c == '=' && s.braces > 0:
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
		case '(':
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
