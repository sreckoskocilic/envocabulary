package report

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/sreckoskocilic/envocabulary/internal/dedup"
	"github.com/sreckoskocilic/envocabulary/internal/inventory"
	"github.com/sreckoskocilic/envocabulary/internal/model"
)

var evalCmdRe = regexp.MustCompile(`(?:^|[;&|]\s*)(eval\s+.+)$`)

type evalSite struct {
	file string
	line int
	text string
	top  bool
	role inventory.Role
}

func collectEvals(files []inventory.File) []evalSite {
	var out []evalSite
	for _, f := range files {
		if f.Role == inventory.RoleOrphan || filepath.Base(f.Path) == ".zlogout" {
			continue
		}
		top := inventory.TopLevelLines(f.Lines)
		embedded := inventory.EmbeddedLines(f.Lines)
		for i, raw := range f.Lines {
			line := strings.TrimSpace(raw)
			if strings.HasPrefix(line, "#") || embedded[i] {
				continue
			}
			m := evalCmdRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			out = append(out, evalSite{
				file: f.Path, line: i + 1, text: strings.Join(strings.Fields(m[1]), " "),
				top: top[i] && strings.HasPrefix(line, "eval "), role: f.Role,
			})
		}
	}
	return out
}

func (r *Report) addRepeatedEvals(sites []evalSite, sets map[evalSite]map[string]bool, lines map[string][]string, home string) {
	previous := map[string]evalSite{}
	for _, s := range sites {
		key := string(s.role) + "\x00" + s.text
		prev, seen := previous[key]
		previous[key] = s
		if !seen {
			continue
		}
		action := "check"
		if prev.top && s.top && prev.file == s.file && quietBetween(lines[s.file], prev.line, s.line, sets[prev]) {
			action = "delete"
		}
		r.Multiple = append(r.Multiple, Finding{
			Action: action,
			Where:  shortPath(s.file, s.line, home),
			Line:   rawLine(lines, s.file, s.line),
			Note:   "same eval as " + shortPath(prev.file, prev.line, home),
		})
	}
}

func quietBetween(lines []string, from, to int, names map[string]bool) bool {
	if names == nil {
		names = map[string]bool{}
	}
	for n := from + 1; n < to; n++ {
		t := strings.TrimSpace(lines[n-1])
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if !inventory.IsPlainDefinition(lines[n-1]) || len(names) == 0 {
			return false
		}
		for name := range names {
			if inventory.Mentions(t, name) {
				return false
			}
		}
	}
	return true
}

func evalSets(sites []evalSite, live *Live) map[evalSite]map[string]bool {
	at := map[string]evalSite{}
	for _, s := range sites {
		at[fmt.Sprintf("%s:%d", s.file, s.line)] = s
	}
	out := map[evalSite]map[string]bool{}
	if live == nil {
		return out
	}
	for _, e := range live.Trace {
		if s, ok := at[fmt.Sprintf("%s:%d", e.File, e.Line)]; ok {
			if out[s] == nil {
				out[s] = map[string]bool{}
			}
			out[s][e.Name] = true
		}
	}
	return out
}

func (r *Report) addEvalOverrides(files []inventory.File, sites []evalSite, sets map[evalSite]map[string]bool, lines map[string][]string, live *Live, home string) {
	setBy := map[string][]evalSite{}
	for _, s := range sites {
		for name := range sets[s] {
			if !model.IsDeferredListVar(name) && !zshListArrays[name] {
				setBy[name] = append(setBy[name], s)
			}
		}
	}
	last := lastWriters(live.Trace)
	for _, f := range files {
		if f.Role == inventory.RoleOrphan {
			continue
		}
		for _, it := range f.Items {
			evals := sameRole(setBy[it.Name], f.Role)
			if len(evals) == 0 || !it.TopLevel || (it.Kind != inventory.KindExport && it.Kind != inventory.KindAssign) {
				continue
			}
			if dedup.Accumulates(dedup.Group{Name: it.Name, Winner: dedup.Occurrence{File: f.Path, Name: it.Name, Line: it.Line}}, lines) {
				continue
			}
			if finding, ok := r.evalOverride(f.Path, it, evals, last[it.Name], lines, home); ok {
				r.Multiple = append(r.Multiple, finding)
			}
		}
	}
}

func (r *Report) evalOverride(file string, it inventory.Item, evals []evalSite, winner model.TraceEntry, lines map[string][]string, home string) (Finding, bool) {
	own := dedup.Occurrence{File: file, Kind: it.Kind, Name: it.Name, Line: it.Line, TopLevel: it.TopLevel}
	for _, s := range evals {
		if s.file != file || s.line <= it.Line {
			continue
		}
		if _, ok := dedup.Removable(dedup.Occurrence{File: s.file, Name: it.Name, Line: s.line, TopLevel: s.top}, own, lines[file]); ok {
			r.NoEffect = append(r.NoEffect, r.deletion(lines, &own, home, "replaced by eval at "+shortPath(s.file, s.line, home)))
			return Finding{}, false
		}
		break
	}
	for _, s := range evals {
		if s.file == winner.File && s.line == winner.Line {
			return r.deletion(lines, &own, home, "eval at "+shortPath(s.file, s.line, home)+" sets it later and wins"), true
		}
	}
	if winner.File == file && winner.Line == it.Line {
		s := evals[len(evals)-1]
		return Finding{
			Action: "check",
			Where:  shortPath(file, it.Line, home),
			Line:   rawLine(lines, file, it.Line),
			Note:   "also set by eval at " + shortPath(s.file, s.line, home) + "; this line wins",
		}, true
	}
	return Finding{}, false
}

func sameRole(sites []evalSite, role inventory.Role) []evalSite {
	var out []evalSite
	for _, s := range sites {
		if s.role == role {
			out = append(out, s)
		}
	}
	return out
}
