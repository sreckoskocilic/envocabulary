package report

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/sreckoskocilic/envocabulary/internal/dangling"
	"github.com/sreckoskocilic/envocabulary/internal/dedup"
	"github.com/sreckoskocilic/envocabulary/internal/inventory"
	"github.com/sreckoskocilic/envocabulary/internal/model"
)

var userHomeDir = os.UserHomeDir

func tildePath(path, home string) string {
	if home == "" {
		return path
	}
	if path == home || strings.HasPrefix(path, home+"/") {
		return "~" + path[len(home):]
	}
	return path
}

type Finding struct {
	Action string
	Where  string
	Line   string
	Note   string
	// Replace is the unmasked new line for action "replace"; never render it.
	Replace string
}

type UnreadableFile struct {
	Path   string
	Reason string
}

type Report struct {
	Generated  time.Time
	Live       bool
	NoEffect   []Finding
	Paths      []Finding
	Multiple   []Finding
	Missing    []Finding
	Unchecked  []Finding
	Unreadable []UnreadableFile
}

func (r Report) Total() int {
	return len(r.NoEffect) + len(r.Paths) + len(r.Multiple) + len(r.Missing)
}

func Build(files []inventory.File) Report {
	return BuildWithLive(files, nil)
}

func BuildWithLive(files []inventory.File, live *Live) Report {
	home, _ := userHomeDir()
	r := Report{Generated: time.Now()}
	for _, f := range files {
		if f.Err != nil {
			r.Unreadable = append(r.Unreadable, UnreadableFile{Path: tildePath(f.Path, home), Reason: f.Err.Error()})
		}
	}
	lines := fileLines(files)
	if live != nil {
		for _, f := range live.PathFiles {
			if _, ok := lines[f.Path]; !ok {
				lines[f.Path] = f.Lines
			}
		}
	}
	r.addDuplicates(files, lines, live, home)
	sites := collectEvals(files)
	sets := evalSets(sites, live)
	r.addRepeatedEvals(sites, lines, home)
	if live != nil {
		r.addEvalOverrides(files, sites, sets, lines, live, home)
	}
	r.Missing = missingTargets(files, lines, home)
	if live != nil {
		r.Live = true
		r.Paths = pathFindings(live, sourcedTwice(files, home), lines, home)
		r.Missing = append(r.Missing, missingCommands(files, live, lines, home)...)
	}
	covered := map[string]bool{}
	for _, found := range [][]Finding{r.NoEffect, r.Paths, r.Multiple, r.Missing} {
		for _, f := range found {
			covered[f.Where] = true
		}
	}
	r.Unchecked = uncheckedLines(files, covered, home, live != nil)
	for _, found := range [][]Finding{r.NoEffect, r.Paths, r.Multiple, r.Missing, r.Unchecked} {
		maskSecrets(found)
	}
	return r
}

func missingTargets(files []inventory.File, lines map[string][]string, home string) []Finding {
	var canonical []inventory.File
	for _, f := range files {
		if f.Role != inventory.RoleOrphan {
			canonical = append(canonical, f)
		}
	}
	found := dangling.Find(canonical)
	out := make([]Finding, 0, len(found))
	for _, d := range found {
		action := "check"
		if d.Kind == inventory.KindSource && deadSource(lines[d.File], d.Line) {
			action = "delete"
		}
		out = append(out, Finding{
			Action: action,
			Where:  shortPath(d.File, d.Line, home),
			Line:   rawLine(lines, d.File, d.Line),
			Note:   d.Value + " does not exist",
		})
	}
	return out
}

var (
	plainSourceRe = regexp.MustCompile(`^(?:source|\.)\s+(?:"([^"\\]+)"|'([^'\\]+)'|([^\s"'\\;&|<>()]+))\s*(?:\s#.*)?$`)
	homeRefRe     = regexp.MustCompile(`\$HOME\b|\$\{HOME\}`)
)

func deadSource(lines []string, n int) bool {
	if !inventory.ProvenTopLevel(lines, n) {
		return false
	}
	m := plainSourceRe.FindStringSubmatch(lines[n-1])
	if len(m) == 0 || strings.Contains(homeRefRe.ReplaceAllString(m[1]+m[2]+m[3], ""), "$") {
		return false
	}
	for _, line := range lines[n:] {
		if t := strings.TrimSpace(line); t != "" && !strings.HasPrefix(t, "#") {
			return !strings.Contains(t, "$?")
		}
	}
	return true
}

func fileLines(files []inventory.File) map[string][]string {
	lines := make(map[string][]string, len(files))
	for i := range files {
		lines[files[i].Path] = files[i].Lines
	}
	return lines
}

func rawLine(lines map[string][]string, file string, n int) string {
	l := lines[file]
	if n < 1 || n > len(l) {
		return ""
	}
	return strings.TrimSpace(l[n-1])
}

func (r *Report) addDuplicates(files []inventory.File, lines map[string][]string, live *Live, home string) {
	var last map[string]model.TraceEntry
	if live != nil {
		last = lastWriters(live.Trace)
	}

	groups := dedup.Find(files)
	for i := range groups {
		g := &groups[i]
		var kept []dedup.Occurrence
		for _, l := range g.Losers {
			if l.Kind != inventory.KindFunction && !openArray(l.Value) {
				if rest, ok := dedup.Reduce(g.Winner, l, lines[l.File]); ok {
					r.NoEffect = append(r.NoEffect, removal(lines, &l, home, rest, l.Name+" is replaced by "+shortPath(g.Winner.File, g.Winner.Line, home)))
					continue
				}
			}
			kept = append(kept, l)
		}
		if len(kept) > 0 && !dedup.Accumulates(*g, lines) {
			r.addMultiple(g, kept, lines, last, home)
		}
	}
}

func (r *Report) addMultiple(g *dedup.Group, kept []dedup.Occurrence, lines map[string][]string, last map[string]model.TraceEntry, home string) {
	if len(kept) == 1 && g.Kind != inventory.KindFunction && dedup.RedundantCopy(kept[0], g.Winner, lines[g.Winner.File]) {
		r.Multiple = append(r.Multiple, removal(lines, &g.Winner, home, "", "same as "+shortPath(kept[0].File, kept[0].Line, home)+", which stays"))
		return
	}
	all := make([]dedup.Occurrence, 0, len(kept)+1)
	all = append(all, kept...)
	all = append(all, g.Winner)
	keep := activeOccurrence(all, g, last)
	for k := range all {
		if all[k] == keep {
			continue
		}
		note := shortPath(keep.File, keep.Line, home) + " is active"
		if keep.Kind != inventory.KindFunction {
			note += ": " + rawLine(lines, keep.File, keep.Line)
		}
		r.Multiple = append(r.Multiple, check(lines, &all[k], home, note))
	}
}

func activeOccurrence(all []dedup.Occurrence, g *dedup.Group, last map[string]model.TraceEntry) dedup.Occurrence {
	if w, ok := last[g.Name]; ok && (g.Kind == inventory.KindExport || g.Kind == inventory.KindAssign) {
		for _, o := range all {
			if o.File == w.File && o.Line == w.Line {
				return o
			}
		}
	}
	return g.Winner
}

func check(lines map[string][]string, o *dedup.Occurrence, home, note string) Finding {
	return Finding{Action: "check", Where: shortPath(o.File, o.Line, home), Line: rawLine(lines, o.File, o.Line), Note: note}
}

func removal(lines map[string][]string, o *dedup.Occurrence, home, rest, note string) Finding {
	f := Finding{Action: "delete", Where: shortPath(o.File, o.Line, home), Line: rawLine(lines, o.File, o.Line), Note: note}
	if rest != "" {
		f.replaceWith(rest)
	}
	return f
}

func (f *Finding) replaceWith(line string) {
	f.Action, f.Replace = "replace", line
	f.Note = "new line: " + line + "\n" + f.Note
}

type sourceLine struct {
	file string
	line int
}

func sourcedTwice(files []inventory.File, home string) map[string]sourceLine {
	runs := map[string]bool{}
	for _, f := range files {
		if f.Role == inventory.RoleCanonicalZsh && filepath.Base(f.Path) != ".zlogout" {
			runs[f.Path] = true
		}
	}
	out := map[string]sourceLine{}
	for _, f := range files {
		if !runs[f.Path] {
			continue
		}
		for _, it := range f.Items {
			if it.Kind != inventory.KindSource {
				continue
			}
			if target := expandHome(it.Name, home); runs[target] && target != f.Path {
				out[target] = sourceLine{file: f.Path, line: it.Line}
			}
		}
	}
	return out
}

func expandHome(p, home string) string {
	for _, prefix := range []string{"~/", "$HOME/", "${HOME}/"} {
		if strings.HasPrefix(p, prefix) && home != "" {
			return filepath.Join(home, p[len(prefix):])
		}
	}
	return p
}

func shortPath(file string, line int, home string) string {
	return fmt.Sprintf("%s:%d", tildePath(file, home), line)
}

func openArray(v string) bool {
	return strings.HasPrefix(v, "(") && !strings.HasSuffix(v, ")")
}
