package report

import (
	"os"
	"regexp"
	"strings"

	"github.com/sreckoskocilic/envocabulary/internal/dangling"
	"github.com/sreckoskocilic/envocabulary/internal/inventory"
	"github.com/sreckoskocilic/envocabulary/internal/model"
)

var (
	leadingVarRe    = regexp.MustCompile(`^\$(?:\{([A-Za-z_][A-Za-z0-9_]*)\}|([A-Za-z_][A-Za-z0-9_]*))`)
	guardedSourceRe = regexp.MustCompile(`^(?:\[\[?|test)\s+-[efr]\s+\S+\s*(?:\]\]?)?\s*&&\s*(?:source|\.)\s+([^\s;&|#]+)\s*(?:#.*)?$`)
	extraAssignRe   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	keywordDefRe    = regexp.MustCompile(`(^|[;&|]\s*)(export|typeset|declare|readonly)\s+[^=]*=`)
	keywordRunRe    = regexp.MustCompile(`(^|[;&|]\s*)(source|\.|eval)\s+\S`)
	arrayAssignRe   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\[[^]]*\])?\+=|^[A-Za-z_][A-Za-z0-9_]*\[[^]]*\]=`)
	zshListArrays   = map[string]bool{"path": true, "fpath": true, "manpath": true, "cdpath": true, "infopath": true}
	notUnderstood   = "unsupported syntax"
	sourcedSkipped  = "sourced file"
	noteThirdParty  = "third-party"
	noteArrayForm   = "array"
	noteUnresolved  = "unresolved path"
)

type gapChecker struct {
	scanned map[string]bool
	vars    map[string]string
	home    string
	live    bool
}

func (c gapChecker) finding(it inventory.Item, hasItem, top bool, line, where string) (Finding, bool) {
	var reason, target string
	switch {
	case hasItem:
		reason, target = itemGap(it, line, c.scanned, c.vars), it.Name
		if reason == noteArrayForm && c.live && it.Name != "infopath" {
			return Finding{}, false
		}
	case top:
		reason = lineGap(line, c.scanned, c.vars)
		if m := guardedSourceRe.FindStringSubmatch(line); m != nil {
			target = m[1]
		}
	}
	if reason == "" {
		return Finding{}, false
	}
	f := Finding{Action: "check", Where: where, Line: line, Note: reason}
	switch reason {
	case noteThirdParty:
		f.Action, f.Line = "skipped", thirdPartyItem(target, c.vars, c.home)
	case noteArrayForm:
		f.Action = "skipped"
	}
	return f, true
}

func uncheckedLines(files []inventory.File, covered map[string]bool, home string, live bool) []Finding {
	c := gapChecker{scanned: map[string]bool{}, vars: definedValues(files), home: home, live: live}
	for _, f := range files {
		c.scanned[f.Path] = true
	}
	var out []Finding
	for _, f := range files {
		if f.Role == inventory.RoleOrphan {
			continue
		}
		items := map[int]inventory.Item{}
		for _, it := range f.Items {
			items[it.Line] = it
		}
		embedded := inventory.EmbeddedLines(f.Lines)
		top := inventory.TopLevelLines(f.Lines)
		for i, raw := range f.Lines {
			n := i + 1
			where := shortPath(f.Path, n, home)
			line := strings.TrimSpace(raw)
			if line == "" || strings.HasPrefix(line, "#") || embedded[i] || covered[where] {
				continue
			}
			it, hasItem := items[n]
			if finding, ok := c.finding(it, hasItem, top[i], line, where); ok {
				out = append(out, finding)
			}
		}
	}
	return out
}

func itemGap(it inventory.Item, line string, scanned map[string]bool, vars map[string]string) string {
	switch it.Kind {
	case inventory.KindSource:
		return sourceGap(it.Name, scanned, vars)
	case inventory.KindExport, inventory.KindAssign:
		if model.IsDeferredListVar(it.Name) {
			return ""
		}
		if zshListArrays[it.Name] {
			return noteArrayForm
		}
		if _, u := dangling.Targets(it.Kind, it.Value); u != dangling.Resolved {
			return noteUnresolved
		}
		if it.Kind == inventory.KindExport && hasExtraAssignment(line) {
			return "multiple assignments"
		}
	case inventory.KindAlias:
		if _, u := dangling.Targets(it.Kind, it.Value); u != dangling.Resolved {
			return noteUnresolved
		}
	case inventory.KindFunction:
	}
	return ""
}

func sourceGap(target string, scanned map[string]bool, vars map[string]string) string {
	targets, u := dangling.Targets(inventory.KindSource, expandVar(target, vars))
	for _, t := range targets {
		if thirdParty(t.Path) {
			return noteThirdParty
		}
	}
	if u != dangling.Resolved {
		return noteUnresolved
	}
	for _, t := range targets {
		if _, err := os.Stat(t.Path); err == nil && !scanned[t.Path] {
			return sourcedSkipped
		}
	}
	return ""
}

var thirdPartyDirs = []string{
	"/.oh-my-zsh/", "/.cargo/", "/.nvm/", "/.rvm/", "/.pyenv/", "/.rbenv/", "/.sdkman/",
	"/.bun/", "/.deno/", "/.fzf", "/.ghcup/", "/.iterm2_shell_integration", "/.zinit/",
	"/.zplug/", "/.antigen/", "/.oh-my-bash/", "/opt/homebrew/", "/usr/local/", "/usr/share/", "/etc/",
}

func thirdPartyItem(target string, vars map[string]string, home string) string {
	targets, _ := dangling.Targets(inventory.KindSource, expandVar(target, vars))
	for _, t := range targets {
		if thirdParty(t.Path) {
			return tildePath(t.Path, home)
		}
	}
	return target
}

func thirdParty(p string) bool {
	for _, d := range thirdPartyDirs {
		if strings.Contains(p, d) {
			return true
		}
	}
	return false
}

func expandVar(target string, vars map[string]string) string {
	t := strings.Trim(target, `"'`)
	if m := leadingVarRe.FindStringSubmatch(t); m != nil {
		name := m[1] + m[2]
		if v, ok := vars[name]; ok && name != "HOME" {
			return v + t[len(m[0]):]
		}
	}
	return t
}

func definedValues(files []inventory.File) map[string]string {
	vars := map[string]string{}
	for _, f := range files {
		if f.Role == inventory.RoleOrphan {
			continue
		}
		for _, it := range f.Items {
			if (it.Kind == inventory.KindExport || it.Kind == inventory.KindAssign) && it.TopLevel {
				vars[it.Name] = it.Value
			}
		}
	}
	return vars
}

func hasExtraAssignment(line string) bool {
	fields := strings.Fields(line)
	for _, f := range fields[min(2, len(fields)):] {
		if extraAssignRe.MatchString(f) {
			return true
		}
	}
	return false
}

func lineGap(line string, scanned map[string]bool, vars map[string]string) string {
	if m := guardedSourceRe.FindStringSubmatch(line); m != nil {
		return sourceGap(m[1], scanned, vars)
	}
	switch {
	case strings.HasPrefix(line, "eval ") || strings.Contains(line, "&& eval ") || strings.Contains(line, "; eval "):
		return "eval"
	case keywordDefRe.MatchString(line), keywordRunRe.MatchString(line), arrayAssignRe.MatchString(line):
		return notUnderstood
	}
	return ""
}
