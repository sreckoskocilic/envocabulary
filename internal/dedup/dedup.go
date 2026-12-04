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

type Blocker struct {
	File string
	Line int
	Text string
}

func Removable(winner, loser Occurrence, lines []string) (Blocker, bool) {
	if !Overrides(winner, loser) {
		return Blocker{}, false
	}
	if winner.File != loser.File {
		return Blocker{}, false
	}
	if loser.Line < 1 || loser.Line >= winner.Line || winner.Line > len(lines) {
		return Blocker{}, false
	}
	if own := lines[loser.Line-1]; !inventory.IsPlainDefinition(own) {
		return Blocker{File: loser.File, Line: loser.Line, Text: strings.TrimSpace(own)}, false
	}
	for n := loser.Line + 1; n < winner.Line; n++ {
		line := lines[n-1]
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if !inventory.IsPlainDefinition(line) || inventory.Mentions(line, loser.Name) {
			return Blocker{File: loser.File, Line: n, Text: t}, false
		}
	}
	if w := lines[winner.Line-1]; readsOwnName(w, winner.Name) {
		return Blocker{File: winner.File, Line: winner.Line, Text: strings.TrimSpace(w)}, false
	}
	return Blocker{}, true
}

func RedundantCopy(first, later Occurrence, lines []string) bool {
	if !Overrides(later, first) || first.File != later.File || first.Value != later.Value {
		return false
	}
	if first.Line < 1 || first.Line >= later.Line || later.Line > len(lines) {
		return false
	}
	if l := lines[later.Line-1]; !inventory.IsPlainDefinition(l) || readsOwnName(l, later.Name) {
		return false
	}
	for n := first.Line + 1; n < later.Line; n++ {
		line := lines[n-1]
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if !inventory.IsPlainDefinition(line) || assigns(line, later.Name) {
			return false
		}
	}
	return true
}

func assigns(line, name string) bool {
	for i := 0; ; {
		j := strings.Index(line[i:], name+"=")
		if j < 0 {
			return false
		}
		start := i + j
		if start == 0 || !isNameByte(line[start-1]) {
			return true
		}
		i = start + 1
	}
}

func isNameByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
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
			if _, ok := Removable(g.Winner, l, lines[l.File]); ok {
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

func SameShells(a, b string) bool {
	return shellScope(a) == shellScope(b)
}
