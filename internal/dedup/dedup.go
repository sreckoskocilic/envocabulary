package dedup

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/sreckoskocilic/envocabulary/internal/inventory"
	"github.com/sreckoskocilic/envocabulary/internal/model"
)

type Occurrence struct {
	File     string
	Kind     inventory.Kind
	Name     string
	Line     int
	Value    string
	TopLevel bool
}

type Group struct {
	Kind   inventory.Kind
	Name   string
	Winner Occurrence
	Losers []Occurrence
}

var dedupKinds = map[inventory.Kind]bool{
	inventory.KindExport:   true,
	inventory.KindAssign:   true,
	inventory.KindAlias:    true,
	inventory.KindFunction: true,
}

func Find(files []inventory.File) []Group {
	type entry struct {
		occ   Occurrence
		rank  int
		shell inventory.Role
	}
	var entries []entry
	rank := 0
	for _, f := range files {
		if f.Role == inventory.RoleOrphan || filepath.Base(f.Path) == ".zlogout" {
			continue
		}
		for _, it := range f.Items {
			if !dedupKinds[it.Kind] {
				continue
			}
			if (it.Kind == inventory.KindExport || it.Kind == inventory.KindAssign) && model.IsDeferredListVar(it.Name) {
				continue
			}
			entries = append(entries, entry{
				occ:   Occurrence{File: f.Path, Kind: it.Kind, Name: it.Name, Line: it.Line, Value: it.Value, TopLevel: it.TopLevel},
				rank:  rank,
				shell: f.Role,
			})
			rank++
		}
	}

	buckets := map[string][]entry{}
	for _, e := range entries {
		key := string(e.shell) + "\x00" + string(groupKind(e.occ.Kind)) + "\x00" + e.occ.Name
		buckets[key] = append(buckets[key], e)
	}

	groups := make([]Group, 0, len(buckets))
	for _, b := range buckets {
		if len(b) < 2 {
			continue
		}
		slices.SortFunc(b, func(a, b entry) int { return cmp.Compare(a.rank, b.rank) })
		winner := b[len(b)-1].occ
		losers := make([]Occurrence, 0, len(b)-1)
		for _, e := range b[:len(b)-1] {
			losers = append(losers, e.occ)
		}
		groups = append(groups, Group{
			Kind:   winner.Kind,
			Name:   winner.Name,
			Winner: winner,
			Losers: losers,
		})
	}

	slices.SortFunc(groups, func(a, b Group) int {
		if c := cmp.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return groups
}

func Overrides(winner, loser Occurrence) bool {
	return winner.TopLevel && loser.TopLevel && shellScope(winner.File) == shellScope(loser.File)
}

func shellScope(path string) string {
	base := filepath.Base(path)
	if base == ".zprofile" || base == ".zlogin" {
		return "zsh-login"
	}
	return path
}

func Removable(winner, loser Occurrence, lines []string) bool {
	rest, ok := Reduce(winner, loser, lines)
	return ok && rest == ""
}

// Reduce returns what must stay of the loser line; "" means the whole line can go.
func Reduce(winner, loser Occurrence, lines []string) (string, bool) {
	if !Overrides(winner, loser) || !ordered(loser, winner, lines) {
		return "", false
	}
	raw := lines[loser.Line-1]
	own, ok := definition(raw)
	if !ok {
		return "", false
	}
	win, ok := definition(lines[winner.Line-1])
	if !ok || own.Prefix != win.Prefix || readsOwnName(lines[winner.Line-1], winner.Name) {
		return "", false
	}
	drop := -1
	for i, w := range own.Words {
		switch {
		case w.Name() == loser.Name && drop < 0:
			drop = i
		case inventory.Mentions(w.Text, loser.Name):
			return "", false
		}
	}
	if drop < 0 || !quiet(lines, loser.Line, winner.Line, func(line string) bool { return inventory.Mentions(line, loser.Name) }) {
		return "", false
	}
	if len(own.Words) == 1 {
		return "", true
	}
	w := own.Words[drop]
	return raw[:w.Start] + strings.TrimLeft(raw[w.End:], " \t"), true
}

func RedundantCopy(first, later Occurrence, lines []string) bool {
	if !Overrides(later, first) || !ordered(first, later, lines) {
		return false
	}
	a, okA := definition(lines[first.Line-1])
	b, okB := definition(lines[later.Line-1])
	if !okA || !okB || a.Prefix != b.Prefix || len(a.Words) != 1 || len(b.Words) != 1 {
		return false
	}
	word := b.Words[0].Text
	if a.Words[0].Text != word || readsOwnName(word, later.Name) {
		return false
	}
	return quiet(lines, first.Line, later.Line, func(line string) bool {
		d, _ := inventory.ParseDefinition(line)
		for _, w := range d.Words {
			if inventory.Mentions(word, w.Name()) {
				return true
			}
		}
		return false
	})
}

func definition(line string) (inventory.Definition, bool) {
	if !inventory.IsPlainDefinition(line) {
		return inventory.Definition{}, false
	}
	return inventory.ParseDefinition(line)
}

func ordered(first, later Occurrence, lines []string) bool {
	return first.File == later.File && first.Line >= 1 && first.Line < later.Line && later.Line <= len(lines)
}

func quiet(lines []string, from, to int, touches func(string) bool) bool {
	for _, line := range lines[from : to-1] {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if !inventory.IsPlainDefinition(line) || touches(line) {
			return false
		}
	}
	return true
}

func Accumulates(g Group, lines map[string][]string) bool {
	all := append([]Occurrence{}, g.Losers...)
	all = append(all, g.Winner)
	for _, o := range all {
		l := lines[o.File]
		if o.Line >= 1 && o.Line <= len(l) && readsOwnName(l[o.Line-1], o.Name) {
			return true
		}
	}
	return false
}

func readsOwnName(line, name string) bool {
	i := strings.Index(line, name+"=")
	if i < 0 {
		return false
	}
	return inventory.Mentions(line[i+len(name)+1:], name)
}

func LoserSet(groups []Group, files []inventory.File) map[string]Occurrence {
	lines := make(map[string][]string, len(files))
	for i := range files {
		lines[files[i].Path] = files[i].Lines
	}
	out := map[string]Occurrence{}
	for i := range groups {
		g := groups[i]
		for _, l := range g.Losers {
			if Removable(g.Winner, l, lines[l.File]) {
				out[Key(l.File, l.Line)] = g.Winner
			}
		}
	}
	return out
}

func Key(file string, line int) string {
	return file + "\x00" + strconv.Itoa(line)
}

func groupKind(k inventory.Kind) inventory.Kind {
	if k == inventory.KindAssign {
		return inventory.KindExport
	}
	return k
}
