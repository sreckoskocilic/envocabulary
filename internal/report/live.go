package report

import (
	"fmt"
	"strings"

	"github.com/sreckoskocilic/envocabulary/internal/inventory"
	"github.com/sreckoskocilic/envocabulary/internal/model"
	"github.com/sreckoskocilic/envocabulary/internal/pathentry"
)

type Live struct {
	Env       map[string]string
	Trace     []model.TraceEntry
	Paths     []pathentry.VarBreakdown
	PathFiles []inventory.File
	Role      inventory.Role
	Commands  map[string]string
}

func lastWriters(trace []model.TraceEntry) map[string]model.TraceEntry {
	m := make(map[string]model.TraceEntry, len(trace))
	for _, e := range trace {
		m[e.Name] = e
	}
	return m
}

func yours(e pathentry.Entry) bool {
	return e.File != "" && !thirdParty(e.File)
}

type pathFix struct {
	file    string
	line    int
	action  string
	note    string
	dirs    []string
	verbDir bool
}

type pathCollector struct {
	home  string
	twice map[string]sourceLine
	lines map[string][]string
	fixes []*pathFix
	index map[string]*pathFix
}

func (c *pathCollector) add(file string, line int, action, note, dir string) {
	k := fmt.Sprintf("%s\x00%d\x00%s\x00%s", file, line, action, note)
	f, ok := c.index[k]
	if !ok {
		f = &pathFix{file: file, line: line, action: action, note: note, verbDir: dir != ""}
		c.index[k] = f
		c.fixes = append(c.fixes, f)
	}
	if dir != "" {
		f.dirs = append(f.dirs, dir)
	}
}

func (c *pathCollector) duplicate(e, prev pathentry.Entry) {
	if !yours(e) {
		return
	}
	dir := tildePath(e.Dir, c.home)
	switch src, twiceLoaded := c.twice[e.File]; {
	case twiceLoaded:
		c.add(src.file, src.line, "delete", "loads "+tildePath(e.File, c.home)+" a second time", "")
	case e.File == prev.File && e.Line == prev.Line:
		c.add(e.File, e.Line, "check", "this line runs twice", "")
	default:
		c.add(e.File, e.Line, "remove", "is already earlier in the list", dir)
	}
}

func (c *pathCollector) scan(b pathentry.VarBreakdown) []pathentry.Entry {
	first := map[string]pathentry.Entry{}
	var dead []pathentry.Entry
	for _, e := range b.Entries {
		if prev, dup := first[e.Dir]; dup {
			c.duplicate(e, prev)
			continue
		}
		first[e.Dir] = e
		if e.Exists != nil && !*e.Exists {
			dead = append(dead, e)
		}
	}
	return dead
}

func pathFindings(live *Live, twice map[string]sourceLine, lines map[string][]string, home string) []Finding {
	c := &pathCollector{home: home, twice: twice, lines: lines, index: map[string]*pathFix{}}
	var missing []pathentry.VarBreakdown
	for _, b := range live.Paths {
		if dead := c.scan(b); len(dead) > 0 {
			missing = append(missing, pathentry.VarBreakdown{Name: b.Name, Entries: dead})
		}
	}
	pathentry.OverrideFromConfig(missing, live.PathFiles)
	for _, b := range missing {
		for _, e := range b.Entries {
			if yours(e) {
				c.add(e.File, e.Line, "remove", "does not exist", tildePath(e.Dir, home))
			}
		}
	}

	out := make([]Finding, 0, len(c.fixes))
	for _, f := range c.fixes {
		note := f.note
		if f.verbDir {
			note = strings.Join(f.dirs, ", ") + " " + note
		}
		out = append(out, Finding{
			Action: f.action,
			Where:  shortPath(f.file, f.line, home),
			Line:   rawLine(lines, f.file, f.line),
			Note:   note,
		})
	}
	return out
}

func slowDefinitions(files []inventory.File, live *Live, lines map[string][]string, home string) []Finding {
	last := lastWriters(live.Trace)
	var out []Finding
	for _, f := range files {
		if f.Role == inventory.RoleOrphan {
			continue
		}
		for _, it := range f.Items {
			if it.Kind != inventory.KindExport && it.Kind != inventory.KindAssign {
				continue
			}
			if model.IsDeferredListVar(it.Name) || !strings.Contains(it.Value, "$(") && !strings.Contains(it.Value, "`") {
				continue
			}
			w, ok := last[it.Name]
			if !ok || w.File != f.Path || w.Line != it.Line {
				continue
			}
			v := live.Env[it.Name]
			if v == "" || strings.ContainsAny(v, "\n\r") {
				continue
			}
			prefix := ""
			if it.Kind == inventory.KindExport {
				prefix = "export "
			}
			out = append(out, Finding{
				Action: "replace",
				Where:  shortPath(f.Path, it.Line, home),
				Line:   rawLine(lines, f.Path, it.Line),
				Note:   "with " + prefix + it.Name + "=" + singleQuote(v),
			})
		}
	}
	return out
}

func singleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
