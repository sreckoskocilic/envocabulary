package report

import (
	"fmt"
	"slices"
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
	file   string
	line   int
	note   string
	dirs   []string
	proven bool
}

type pathCollector struct {
	home  string
	twice map[string]sourceLine
	lines map[string][]string
	fixes []*pathFix
	index map[string]*pathFix
}

func (c *pathCollector) add(fix pathFix, dir string) {
	k := fmt.Sprintf("%s\x00%d\x00%s\x00%t", fix.file, fix.line, fix.note, fix.proven)
	f, ok := c.index[k]
	if !ok {
		f = &fix
		c.index[k] = f
		c.fixes = append(c.fixes, f)
	}
	if dir != "" {
		f.dirs = append(f.dirs, dir)
	}
}

func (c *pathCollector) duplicate(name string, e, prev pathentry.Entry) {
	if !yours(e) {
		return
	}
	switch src, twiceLoaded := c.twice[e.File]; {
	case twiceLoaded:
		c.add(pathFix{file: src.file, line: src.line, note: "loads " + tildePath(e.File, c.home) + " a second time in a login shell; other shells may need this line"}, "")
	case e.File == prev.File && e.Line == prev.Line:
		c.add(pathFix{file: e.File, line: e.Line, note: "this line runs twice"}, "")
	default:
		c.add(pathFix{file: e.File, line: e.Line, note: "already earlier in the list", proven: name == "PATH" && c.survives(prev, e)}, e.Dir)
	}
}

// survives: the kept entry must be added first, or commands between the two lines lose it.
func (c *pathCollector) survives(kept, dropped pathentry.Entry) bool {
	l := c.lines[kept.File]
	return kept.File == dropped.File && kept.Line >= 1 && kept.Line < dropped.Line && kept.Line <= len(l) &&
		inventory.IsPlainDefinition(l[kept.Line-1]) && inventory.ProvenTopLevel(l, kept.Line)
}

func (c *pathCollector) finding(f *pathFix, alone bool) Finding {
	out := Finding{Action: "check", Where: shortPath(f.file, f.line, c.home), Line: rawLine(c.lines, f.file, f.line), Note: f.note}
	if len(f.dirs) == 0 {
		return out
	}
	shown := make([]string, len(f.dirs))
	for i, d := range f.dirs {
		shown[i] = tildePath(d, c.home)
	}
	out.Note = strings.Join(shown, ", ") + ": " + f.note
	if !f.proven || !alone {
		return out
	}
	rest, ok := withoutDirs(c.lines[f.file], f.line, f.dirs, c.home)
	switch {
	case !ok:
	case rest == "":
		out.Action = "delete"
	default:
		out.replaceWith(rest)
	}
	return out
}

func withoutDirs(lines []string, n int, dirs []string, home string) (string, bool) {
	if n < 1 || n > len(lines) || !inventory.IsPlainDefinition(lines[n-1]) || !inventory.ProvenTopLevel(lines, n) {
		return "", false
	}
	raw := lines[n-1]
	d, ok := inventory.ParseDefinition(raw)
	if !ok || len(d.Words) != 1 || d.Words[0].Name() != "PATH" {
		return "", false
	}
	w := d.Words[0]
	quote, value := unquote(strings.TrimPrefix(w.Text, "PATH="))
	bare := strings.NewReplacer("${HOME}", "", "${PATH}", "").Replace(value)
	if strings.ContainsAny(bare, "\"'\\{(") {
		return "", false
	}
	kept, ok := dropDirs(strings.Split(value, ":"), quote, dirs, home)
	if !ok {
		return "", false
	}
	if len(kept) == 1 && (kept[0] == "$PATH" || kept[0] == "${PATH}") {
		return "", true
	}
	return raw[:w.Start] + "PATH=" + quote + strings.Join(kept, ":") + quote + raw[w.End:], true
}

func dropDirs(segments []string, quote string, dirs []string, home string) ([]string, bool) {
	var kept []string
	dropped := map[string]int{}
	for _, seg := range segments {
		if dir := literalDir(seg, quote, home); slices.Contains(dirs, dir) {
			dropped[dir]++
		} else {
			kept = append(kept, seg)
		}
	}
	for _, dir := range dirs {
		if dropped[dir] != 1 {
			return nil, false
		}
	}
	return kept, len(kept) > 0
}

func unquote(s string) (quote, value string) {
	if len(s) > 1 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[:1], s[1 : len(s)-1]
	}
	return "", s
}

func literalDir(seg, quote, home string) string {
	if quote == "'" || quote == `"` && strings.HasPrefix(seg, "~") {
		return seg
	}
	return expandHome(seg, home)
}

func (c *pathCollector) scan(b pathentry.VarBreakdown) []pathentry.Entry {
	first := map[string]pathentry.Entry{}
	var dead []pathentry.Entry
	for _, e := range b.Entries {
		if prev, dup := first[e.Dir]; dup {
			c.duplicate(b.Name, e, prev)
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
				c.add(pathFix{file: e.File, line: e.Line, note: "does not exist; it can go if you no longer need it", proven: b.Name == "PATH"}, e.Dir)
			}
		}
	}

	perLine := map[string]int{}
	for _, f := range c.fixes {
		perLine[shortPath(f.file, f.line, home)]++
	}
	out := make([]Finding, 0, len(c.fixes))
	for _, f := range c.fixes {
		out = append(out, c.finding(f, perLine[shortPath(f.file, f.line, home)] == 1))
	}
	return out
}
