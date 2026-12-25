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
	role inventory.Role
}

func collectEvals(files []inventory.File) []evalSite {
	var out []evalSite
	for _, f := range files {
		if f.Role == inventory.RoleOrphan || filepath.Base(f.Path) == ".zlogout" {
			continue
		}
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
				role: f.Role,
			})
		}
	}
	return out
}

func (r *Report) addRepeatedEvals(sites []evalSite, lines map[string][]string, home string) {
	previous := map[string]evalSite{}
	for _, s := range sites {
		key := string(s.role) + "\x00" + s.text
		prev, seen := previous[key]
		previous[key] = s
		if !seen {
			continue
		}
		r.Multiple = append(r.Multiple, Finding{
			Action: "check",
			Where:  shortPath(s.file, s.line, home),
			Line:   rawLine(lines, s.file, s.line),
			Note:   "same eval as " + shortPath(prev.file, prev.line, home),
		})
	}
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
			if finding, ok := evalOverride(f.Path, it, evals, last[it.Name], lines, home); ok {
				r.Multiple = append(r.Multiple, finding)
			}
		}
	}
}

func evalOverride(file string, it inventory.Item, evals []evalSite, winner model.TraceEntry, lines map[string][]string, home string) (Finding, bool) {
	own := dedup.Occurrence{File: file, Kind: it.Kind, Name: it.Name, Line: it.Line, TopLevel: it.TopLevel}
	for _, s := range evals {
		if s.file == winner.File && s.line == winner.Line {
			return check(lines, &own, home, "eval at "+shortPath(s.file, s.line, home)+" sets it later and wins"), true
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
