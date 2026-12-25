package dedup

import (
	"reflect"
	"testing"

	"github.com/sreckoskocilic/envocabulary/internal/inventory"
)

func TestFind(t *testing.T) {
	files := []inventory.File{
		{Path: "/z/.zprofile", Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "JAVA_HOME", Line: 10},
			{Kind: inventory.KindExport, Name: "EDITOR", Line: 11},
			{Kind: inventory.KindExport, Name: "GOPATH", Line: 15},
			{Kind: inventory.KindExport, Name: "GOPATH", Line: 20},
		}},
		{Path: "/z/.zshrc", Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "JAVA_HOME", Line: 5},
			{Kind: inventory.KindAlias, Name: "ll", Line: 7},
			{Kind: inventory.KindSource, Name: "~/.zprofile", Line: 9},
		}},
	}

	groups := Find(files)

	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d: %+v", len(groups), groups)
	}

	var javaGroup, gopathGroup *Group
	for i := range groups {
		switch groups[i].Name {
		case "JAVA_HOME":
			javaGroup = &groups[i]
		case "GOPATH":
			gopathGroup = &groups[i]
		}
	}
	if javaGroup == nil || gopathGroup == nil {
		t.Fatalf("missing expected group: %+v", groups)
	}

	wantJavaWinner := Occurrence{File: "/z/.zshrc", Kind: inventory.KindExport, Name: "JAVA_HOME", Line: 5}
	if !reflect.DeepEqual(javaGroup.Winner, wantJavaWinner) {
		t.Errorf("JAVA_HOME winner got %+v want %+v", javaGroup.Winner, wantJavaWinner)
	}
	if len(javaGroup.Losers) != 1 || javaGroup.Losers[0].File != "/z/.zprofile" || javaGroup.Losers[0].Line != 10 {
		t.Errorf("JAVA_HOME losers got %+v", javaGroup.Losers)
	}

	if gopathGroup.Winner.Line != 20 {
		t.Errorf("GOPATH winner line got %d want 20", gopathGroup.Winner.Line)
	}
	if len(gopathGroup.Losers) != 1 || gopathGroup.Losers[0].Line != 15 {
		t.Errorf("GOPATH losers got %+v", gopathGroup.Losers)
	}
}

func TestFindIgnoresSources(t *testing.T) {
	files := []inventory.File{
		{Path: "/a", Items: []inventory.Item{{Kind: inventory.KindSource, Name: "foo", Line: 1}}},
		{Path: "/b", Items: []inventory.Item{{Kind: inventory.KindSource, Name: "foo", Line: 1}}},
	}
	if groups := Find(files); len(groups) != 0 {
		t.Errorf("expected sources to be excluded from dedup, got %+v", groups)
	}
}

func TestFindExcludesDeferredListVars(t *testing.T) {
	files := []inventory.File{
		{Path: "/a", Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "PATH", Line: 1},
			{Kind: inventory.KindExport, Name: "MANPATH", Line: 2},
			{Kind: inventory.KindExport, Name: "DYLD_LIBRARY_PATH", Line: 3},
		}},
		{Path: "/b", Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "PATH", Line: 1},
			{Kind: inventory.KindExport, Name: "MANPATH", Line: 2},
			{Kind: inventory.KindExport, Name: "DYLD_LIBRARY_PATH", Line: 3},
		}},
	}
	if groups := Find(files); len(groups) != 0 {
		t.Errorf("expected deferred-list-vars to be excluded, got %+v", groups)
	}
}

func TestFindExcludesOrphans(t *testing.T) {
	files := []inventory.File{
		{Path: "/u/.zshrc", Role: inventory.RoleCanonicalZsh, Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "EDITOR", Line: 1, Value: "vim"},
		}},
		{Path: "/u/.zshrc.backup", Role: inventory.RoleOrphan, Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "EDITOR", Line: 1, Value: "nano"},
		}},
	}
	if groups := Find(files); len(groups) != 0 {
		t.Errorf("a never-sourced backup must not win over a live file, got %+v", groups)
	}
}

func TestFindSeparatesShells(t *testing.T) {
	files := []inventory.File{
		{Path: "/u/.zshrc", Role: inventory.RoleCanonicalZsh, Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "FOO", Line: 1, Value: "zsh"},
		}},
		{Path: "/u/.bashrc", Role: inventory.RoleCanonicalBash, Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "FOO", Line: 1, Value: "bash"},
		}},
	}
	if groups := Find(files); len(groups) != 0 {
		t.Errorf("zsh and bash never both run, so they cannot shadow each other; got %+v", groups)
	}
}

func TestFind_MixedKindsSortCorrectly(t *testing.T) {
	files := []inventory.File{
		{Path: "/a", Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "FOO", Line: 1},
			{Kind: inventory.KindAlias, Name: "ll", Line: 2},
		}},
		{Path: "/b", Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "FOO", Line: 1},
			{Kind: inventory.KindAlias, Name: "ll", Line: 2},
		}},
	}
	groups := Find(files)
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d; cannot check ordering", len(groups))
	}
	if groups[0].Kind != inventory.KindAlias || groups[1].Kind != inventory.KindExport {
		t.Errorf("expected alias before export; got %s, %s", groups[0].Kind, groups[1].Kind)
	}
}

func TestFindNoDuplicatesReturnsEmpty(t *testing.T) {
	files := []inventory.File{
		{Path: "/a", Items: []inventory.Item{{Kind: inventory.KindExport, Name: "UNIQUE", Line: 1}}},
	}
	if groups := Find(files); len(groups) != 0 {
		t.Errorf("expected no groups, got %+v", groups)
	}
}

func TestLoserSet(t *testing.T) {
	files := []inventory.File{{Path: "/a", Lines: []string{
		"X=1",
		`echo "$X"`,
		"X=2",
		"# note",
		"",
		"Y=1",
		"X=3",
	}}}
	groups := []Group{
		{
			Kind: inventory.KindExport, Name: "X",
			Winner: Occurrence{File: "/a", Name: "X", Line: 7, TopLevel: true},
			Losers: []Occurrence{
				{File: "/a", Name: "X", Line: 1, TopLevel: true},
				{File: "/a", Name: "X", Line: 3, TopLevel: true},
			},
		},
	}
	set := LoserSet(groups, files)
	if len(set) != 1 {
		t.Fatalf("only line 3 has nothing but plain definitions before the winner; got %v", set)
	}
	if _, ok := set[Key("/a", 3)]; !ok {
		t.Errorf("expected /a:3 in loser set")
	}
}

func TestRemovable(t *testing.T) {
	lines := []string{
		`export ZSH="$HOME/.oh-my-zsh"`,
		"source $ZSH/oh-my-zsh.sh",
		`export ZSH="$HOME/.oh-my-zsh"`,
		"export EDITOR=vim; echo hi",
		"alias g=git",
		"export EDITOR=vim",
		"export PAGER=less",
		"export LESS=-R",
		"# comment",
		"export PAGER=less",
		"export A=1",
		"echo $A",
		"export A=1",
	}
	at := func(name string, line int) Occurrence {
		return Occurrence{File: "/z/.zshrc", Name: name, Line: line, TopLevel: true}
	}
	tests := []struct {
		name          string
		winner, loser Occurrence
		lines         []string
		wantOK        bool
	}{
		{"source reads the var in between", at("ZSH", 3), at("ZSH", 1), lines, false},
		{"loser line runs a command", at("EDITOR", 6), at("EDITOR", 4), lines, false},
		{"only definitions and comments between", at("PAGER", 10), at("PAGER", 7), lines, true},
		{"plain command between", at("A", 13), at("A", 11), lines, false},
		{
			"other startup files run between",
			Occurrence{File: "/z/.zlogin", Name: "X", Line: 1, TopLevel: true},
			Occurrence{File: "/z/.zprofile", Name: "X", Line: 1, TopLevel: true},
			nil, false,
		},
		{"not overridden", at("PAGER", 10), Occurrence{File: "/z/.zshrc", Name: "PAGER", Line: 7}, lines, false},
		{"lines missing", at("PAGER", 10), at("PAGER", 7), nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if ok := Removable(tc.winner, tc.loser, tc.lines); ok != tc.wantOK {
				t.Errorf("Removable = %v, want %v", ok, tc.wantOK)
			}
		})
	}
}

func TestFindExcludesZlogout(t *testing.T) {
	files := []inventory.File{
		{Path: "/z/.zshrc", Role: inventory.RoleCanonicalZsh, Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "EDITOR", Line: 1, Value: "vim"},
		}},
		{Path: "/z/.zlogout", Role: inventory.RoleCanonicalZsh, Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "EDITOR", Line: 1, Value: "nano"},
		}},
	}
	if groups := Find(files); len(groups) != 0 {
		t.Errorf(".zlogout runs at logout and must not win or lose; got %+v", groups)
	}
}

func TestFindGroupsExportWithAssign(t *testing.T) {
	files := []inventory.File{
		{Path: "/z/.zshenv", Role: inventory.RoleCanonicalZsh, Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "LESS", Line: 1, Value: "-R"},
		}},
		{Path: "/z/.zshrc", Role: inventory.RoleCanonicalZsh, Items: []inventory.Item{
			{Kind: inventory.KindAssign, Name: "LESS", Line: 4, Value: "-X"},
		}},
	}
	groups := Find(files)
	if len(groups) != 1 {
		t.Fatalf("export LESS and LESS= are the same variable; got %+v", groups)
	}
	if groups[0].Winner.Line != 4 || groups[0].Winner.Kind != inventory.KindAssign {
		t.Errorf("winner got %+v, want .zshrc:4 assign", groups[0].Winner)
	}
}

func TestOverrides(t *testing.T) {
	top := func(file string) Occurrence { return Occurrence{File: file, TopLevel: true} }
	tests := []struct {
		name          string
		winner, loser Occurrence
		want          bool
	}{
		{"same file, both top level", top("/z/.zshrc"), top("/z/.zshrc"), true},
		{"zprofile and zlogin run in the same shells", top("/z/.zlogin"), top("/z/.zprofile"), true},
		{"zshenv also runs in scripts", top("/z/.zshrc"), top("/z/.zshenv"), false},
		{"zprofile runs in non-interactive login shells", top("/z/.zshrc"), top("/z/.zprofile"), false},
		{"bash_profile is not read by non-login shells", top("/z/.bashrc"), top("/z/.bash_profile"), false},
		{"profile is read by sh", top("/z/.bash_profile"), top("/z/.profile"), false},
		{"loser inside a block", top("/z/.zshrc"), Occurrence{File: "/z/.zshrc"}, false},
		{"winner inside a block", Occurrence{File: "/z/.zshrc"}, top("/z/.zshrc"), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Overrides(tc.winner, tc.loser); got != tc.want {
				t.Errorf("Overrides = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRemovable_WinnerReadsTheOldValue(t *testing.T) {
	lines := []string{
		"export FOO=1",
		`export FOO="$FOO:2"`,
		"alias ll='ls'",
		"alias ll='ll -G'",
		"export BAR=1",
		"export BAR=2",
	}
	at := func(name string, line int) Occurrence {
		return Occurrence{File: "/z/.zshrc", Name: name, Line: line, TopLevel: true}
	}
	if ok := Removable(at("FOO", 2), at("FOO", 1), lines); ok {
		t.Error("FOO=1 is read by the next line; deleting it changes FOO")
	}
	if ok := Removable(at("ll", 4), at("ll", 3), lines); ok {
		t.Error("the later alias uses the earlier one")
	}
	if ok := Removable(at("BAR", 6), at("BAR", 5), lines); !ok {
		t.Error("BAR=2 does not read BAR")
	}
}

func TestAccumulates(t *testing.T) {
	lines := map[string][]string{"/z": {"FOO=1", `FOO="$FOO 2"`, "BAR=1", "BAR=2"}}
	foo := Group{Name: "FOO", Winner: Occurrence{File: "/z", Name: "FOO", Line: 2}, Losers: []Occurrence{{File: "/z", Name: "FOO", Line: 1}}}
	bar := Group{Name: "BAR", Winner: Occurrence{File: "/z", Name: "BAR", Line: 4}, Losers: []Occurrence{{File: "/z", Name: "BAR", Line: 3}}}
	if !Accumulates(foo, lines) || Accumulates(bar, lines) {
		t.Error("FOO extends itself, BAR does not")
	}
}

func TestRedundantCopy(t *testing.T) {
	at := func(file string, line int) Occurrence {
		return Occurrence{File: file, Name: "X", Line: line, Value: "1", TopLevel: true}
	}
	tests := []struct {
		name  string
		lines []string
		first Occurrence
		later Occurrence
		want  bool
	}{
		{"nothing between", []string{"export X=1", "", "export X=1"}, at("/z/.zshrc", 1), at("/z/.zshrc", 3), true},
		{"a read between sees the same value", []string{"export X=1", "Y=$X", "export X=1"}, at("/z/.zshrc", 1), at("/z/.zshrc", 3), true},
		{"unset between", []string{"export X=1", "unset X", "export X=1"}, at("/z/.zshrc", 1), at("/z/.zshrc", 3), false},
		{"source between can change it", []string{"export X=1", "source ~/.h", "export X=1"}, at("/z/.zshrc", 1), at("/z/.zshrc", 3), false},
		{"second assignment on a line between", []string{"export X=1", "export A=1 X=2", "export X=1"}, at("/z/.zshrc", 1), at("/z/.zshrc", 3), false},
		{"different files", []string{"export X=1"}, at("/z/.zprofile", 1), at("/z/.zlogin", 1), false},
		{"different values", []string{"export X=1", "export X=2"}, at("/z/.zshrc", 1), Occurrence{File: "/z/.zshrc", Name: "X", Line: 2, Value: "2", TopLevel: true}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := RedundantCopy(tc.first, tc.later, tc.lines); got != tc.want {
				t.Errorf("RedundantCopy = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestReduce(t *testing.T) {
	at := func(line int) Occurrence {
		return Occurrence{File: "/z/.zshrc", Name: "A", Line: line, TopLevel: true}
	}
	tests := []struct {
		name  string
		lines []string
		rest  string
		ok    bool
	}{
		{"whole line", []string{"export A=1", "export A=2"}, "", true},
		{"second assignment stays", []string{"export A=1 B=2 # note", "export A=2"}, "export B=2 # note", true},
		{"second assignment reads it", []string{"export A=1 B=$A", "export A=2"}, "", false},
		{"command on the same line", []string{"A=1 touch x", "A=2"}, "", false},
		{"command with its own variable between", []string{"A=1", "X=1 printenv", "A=2"}, "", false},
		{"export flag would be lost", []string{"export A=1", "A=2"}, "", false},
		{"HOME between changes ~", []string{"A=1", "HOME=/x", "A=2"}, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rest, ok := Reduce(at(len(tc.lines)), at(1), tc.lines)
			if rest != tc.rest || ok != tc.ok {
				t.Errorf("Reduce = %q, %v; want %q, %v", rest, ok, tc.rest, tc.ok)
			}
		})
	}
}

func TestRedundantCopy_NeedsTheSameEffect(t *testing.T) {
	at := func(line int) Occurrence {
		return Occurrence{File: "/z/.bashrc", Name: "A", Line: line, Value: "$B", TopLevel: true}
	}
	for name, lines := range map[string][]string{
		"export flag":         {"A=$B", "C=$A", "export A=$B"},
		"quotes":              {`export A="$B"`, "C=$A", "export A='$B'"},
		"value changed since": {"export A=$B", "B=2", "export A=$B"},
	} {
		if RedundantCopy(at(1), at(3), lines) {
			t.Errorf("%s: the later line is not a copy", name)
		}
	}
}
