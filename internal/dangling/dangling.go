package dangling

import (
	"errors"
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
	vars := DefinedValues(files)
	var out []Finding
	for _, f := range files {
		for _, it := range f.Items {
			out = append(out, check(f.Path, it, vars)...)
		}
	}
	return out
}

func DefinedValues(files []inventory.File) map[string]string {
	vars := map[string]string{}
	for _, f := range files {
		if f.Role == inventory.RoleOrphan {
			continue
		}
		for _, it := range f.Items {
			if (it.Kind == inventory.KindExport || it.Kind == inventory.KindAssign) && it.TopLevel && !model.IsDeferredListVar(it.Name) {
				vars[it.Name] = it.Value
			}
		}
	}
	return vars
}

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

func Targets(kind inventory.Kind, value string) ([]Target, Unresolved) {
	return TargetsWith(kind, value, nil)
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
		for _, f := range strings.Fields(value) {
			candidates = append(candidates, strings.Trim(f, `"';&|()`))
		}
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
