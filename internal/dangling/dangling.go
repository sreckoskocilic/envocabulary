package dangling

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/sreckoskocilic/envocabulary/internal/inventory"
	"github.com/sreckoskocilic/envocabulary/internal/model"
)

type Reason string

const (
	ReasonSourceMissing Reason = "source target missing"
	ReasonPathMissing   Reason = "path does not exist"
)

type Unresolved string

const (
	Resolved      Unresolved = ""
	UsesVariable  Unresolved = "variable"
	RelativePath  Unresolved = "relative"
	OtherUserHome Unresolved = "other-user"
	NotOnePath    Unresolved = "pattern"
)

type Finding struct {
	File   string
	Line   int
	Kind   inventory.Kind
	Name   string
	Value  string
	Reason Reason
}

type Target struct {
	Shown string
	Path  string
}

var flagPathRe = regexp.MustCompile(`^-[LIF](\S+)$`)

func Find(files []inventory.File) []Finding {
	byShell := map[bool]map[string]string{true: DefinedValues(files, true), false: DefinedValues(files, false)}
	var out []Finding
	for _, f := range files {
		vars := byShell[IsBash(f)]
		for _, it := range f.Items {
			if it.Kind == inventory.KindSource && guarded(f.Lines, it) {
				continue
			}
			out = append(out, check(f.Path, it, vars)...)
		}
	}
	return out
}

func IsBash(f inventory.File) bool {
	return f.Role == inventory.RoleCanonicalBash || f.Role == inventory.RoleOrphan && !inventory.IsShellOrphan(f.Path, false)
}

var fileTestRe = regexp.MustCompile(`(?:\[|\btest)\s+!?\s*-[efrsLh]\s`)

func guarded(lines []string, it inventory.Item) bool {
	if it.TopLevel || it.Line > len(lines) {
		return false
	}
	for _, line := range lines[:it.Line] {
		if fileTestRe.MatchString(line) && strings.Contains(line, it.Name) {
			return true
		}
	}
	return false
}

// DefinedValues leaves out a variable that any line may set to another value.
func DefinedValues(files []inventory.File, bash bool) map[string]string {
	vars := map[string]string{}
	unsure := map[string]bool{}
	for _, f := range files {
		if f.Role == inventory.RoleOrphan || IsBash(f) != bash {
			continue
		}
		known := map[string]bool{}
		for _, it := range f.Items {
			if (it.Kind != inventory.KindExport && it.Kind != inventory.KindAssign) || model.IsDeferredListVar(it.Name) {
				continue
			}
			if v, seen := vars[it.Name]; !it.TopLevel || seen && v != it.Value {
				unsure[it.Name] = true
			}
			vars[it.Name] = it.Value
			known[fmt.Sprintf("%s:%d", it.Name, it.Line)] = true
		}
		markOtherAssignments(f.Lines, known, unsure)
	}
	for name := range unsure {
		delete(vars, name)
	}
	return vars
}

func markOtherAssignments(lines []string, known, unsure map[string]bool) {
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		for _, m := range anyAssignRe.FindAllStringSubmatch(line, -1) {
			if !known[fmt.Sprintf("%s:%d", m[1], i+1)] {
				unsure[m[1]] = true
			}
		}
	}
}

var anyAssignRe = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\+?=`)

func check(filePath string, it inventory.Item, vars map[string]string) []Finding {
	reason := ReasonPathMissing
	value := it.Value
	switch it.Kind {
	case inventory.KindSource:
		reason, value = ReasonSourceMissing, it.Name
	case inventory.KindExport, inventory.KindAssign:
		if model.IsDeferredListVar(it.Name) {
			return nil
		}
	case inventory.KindAlias:
	case inventory.KindFunction:
		return nil
	default:
		return nil
	}
	targets, _ := TargetsWith(it.Kind, value, vars)
	var out []Finding
	for _, t := range targets {
		if !exists(t.Path) {
			out = append(out, Finding{File: filePath, Line: it.Line, Kind: it.Kind, Name: it.Name, Value: t.Shown, Reason: reason})
		}
	}
	return out
}

func TargetsWith(kind inventory.Kind, value string, vars map[string]string) ([]Target, Unresolved) {
	var candidates []string
	switch kind {
	case inventory.KindSource:
		candidates = []string{strings.Trim(value, `"'`)}
	case inventory.KindExport, inventory.KindAssign:
		if strings.Contains(value, "://") {
			return nil, Resolved
		}
		candidates = valueCandidates(value)
	case inventory.KindAlias:
		if strings.Contains(value, "://") {
			return nil, Resolved
		}
		return aliasTargets(value, vars)
	case inventory.KindFunction:
	}
	var targets []Target
	unresolved := Resolved
	for _, c := range candidates {
		if c == "" || !strings.Contains(c, "/") && c != "~" && kind != inventory.KindSource {
			continue
		}
		abs, problem := resolve(substitute(c, vars))
		if problem != Resolved {
			unresolved = problem
			continue
		}
		targets = append(targets, Target{Shown: c, Path: abs})
	}
	return targets, unresolved
}

func aliasTargets(value string, vars map[string]string) ([]Target, Unresolved) {
	var targets []Target
	unresolved := Resolved
	for _, w := range aliasWords(value) {
		if !strings.Contains(w.text, "/") && w.text != "~" {
			continue
		}
		abs, problem := resolve(substitute(w.text, vars))
		if problem == Resolved && w.quoted && strings.Contains(w.text, " ") && !exists(abs) {
			problem = NotOnePath
		}
		if problem != Resolved {
			unresolved = problem
			continue
		}
		targets = append(targets, Target{Shown: w.text, Path: abs})
	}
	return targets, unresolved
}

type aliasWord struct {
	text   string
	quoted bool
}

type aliasScan struct {
	out      []aliasWord
	word     strings.Builder
	quoted   bool
	redirect bool
}

// A redirect target is dropped: the command may create that file.
func (s *aliasScan) flush() {
	if s.word.Len() > 0 {
		if !s.redirect {
			s.out = append(s.out, aliasWord{s.word.String(), s.quoted})
		}
		s.redirect = false
	}
	s.word.Reset()
	s.quoted = false
}

func aliasWords(value string) []aliasWord {
	var s aliasScan
	var quote byte
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case c == '\\' && quote != '\'' && i+1 < len(value):
			i++
			s.word.WriteByte(value[i])
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				s.word.WriteByte(c)
			}
		case c == '"' || c == '\'':
			quote, s.quoted = c, true
		case strings.IndexByte(" \t;&|()<>", c) >= 0:
			s.flush()
			s.redirect = s.redirect || c == '>'
		default:
			s.word.WriteByte(c)
		}
	}
	s.flush()
	return s.out
}

func valueCandidates(value string) []string {
	var flags []string
	for _, f := range strings.Fields(value) {
		if m := flagPathRe.FindStringSubmatch(f); m != nil {
			flags = append(flags, m[1])
		}
	}
	if len(flags) > 0 {
		return flags
	}
	if strings.Contains(value, ":") {
		return strings.Split(value, ":")
	}
	return []string{value}
}

var varRe = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}|\$([A-Za-z_][A-Za-z0-9_]*)`)

func substitute(p string, vars map[string]string) string {
	for range 5 {
		changed := false
		p = varRe.ReplaceAllStringFunc(p, func(ref string) string {
			m := varRe.FindStringSubmatch(ref)
			name := m[1] + m[2]
			v, ok := vars[name]
			if !ok || name == "HOME" {
				return ref
			}
			changed = true
			return v
		})
		if !changed {
			break
		}
	}
	return p
}

func resolve(p string) (string, Unresolved) {
	p = expand(p)
	switch {
	case p == "":
		return "", OtherUserHome
	case strings.ContainsAny(p, "$`"):
		return "", UsesVariable
	case strings.ContainsAny(p, "*?["):
		return "", NotOnePath
	case !strings.HasPrefix(p, "/"):
		return "", RelativePath
	}
	return p, Resolved
}

func expand(p string) string {
	for _, prefix := range []string{"~/", "$HOME/", "${HOME}/"} {
		if strings.HasPrefix(p, prefix) {
			home, err := os.UserHomeDir()
			if err != nil {
				return ""
			}
			return filepath.Join(home, p[len(prefix):])
		}
	}
	switch p {
	case "~", "$HOME", "${HOME}":
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		return home
	}
	if strings.HasPrefix(p, "~") {
		return ""
	}
	return p
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return !errors.Is(err, fs.ErrNotExist)
}
