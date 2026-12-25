package dangling

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sreckoskocilic/envocabulary/internal/inventory"
)

func TestTargets(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	tests := []struct {
		kind       inventory.Kind
		value      string
		want       []string
		unresolved Unresolved
	}{
		{inventory.KindExport, "vim", nil, Resolved},
		{inventory.KindExport, "/usr/local/bin", []string{"/usr/local/bin"}, Resolved},
		{inventory.KindExport, "~/Projects", []string{home + "/Projects"}, Resolved},
		{inventory.KindExport, "$HOME/.oh-my-zsh", []string{home + "/.oh-my-zsh"}, Resolved},
		{inventory.KindExport, "${HOME}/go", []string{home + "/go"}, Resolved},
		{inventory.KindExport, "/a/lib:/b/lib", []string{"/a/lib", "/b/lib"}, Resolved},
		{inventory.KindExport, "-L/usr/local/opt/icu4c/lib -lfoo", []string{"/usr/local/opt/icu4c/lib"}, Resolved},
		{inventory.KindExport, "https://example.com/x", nil, Resolved},
		{inventory.KindExport, "/opt/$VER/bin", nil, UsesVariable},
		{inventory.KindExport, "$(brew --prefix)/opt", nil, UsesVariable},
		{inventory.KindExport, "foo/bar", nil, RelativePath},
		{inventory.KindExport, "~bob/x", nil, OtherUserHome},
		{inventory.KindAlias, "cd ~/code && ls", []string{home + "/code"}, Resolved},
		{inventory.KindAlias, `bun "/opt/x.cjs"`, []string{"/opt/x.cjs"}, Resolved},
		{inventory.KindAlias, "python ./run.py", nil, RelativePath},
		{inventory.KindAlias, "ls -la", nil, Resolved},
		{inventory.KindSource, `"$HOME/.cargo/env"`, []string{home + "/.cargo/env"}, Resolved},
		{inventory.KindSource, "relative.zsh", nil, RelativePath},
		{inventory.KindSource, "$ZSH/oh-my-zsh.sh", nil, UsesVariable},
		{inventory.KindFunction, "", nil, Resolved},
	}
	for _, tc := range tests {
		got, u := TargetsWith(tc.kind, tc.value, nil)
		var paths []string
		for _, g := range got {
			paths = append(paths, g.Path)
		}
		if !reflect.DeepEqual(paths, tc.want) || u != tc.unresolved {
			t.Errorf("Targets(%s, %q) = %v, %q; want %v, %q", tc.kind, tc.value, paths, u, tc.want, tc.unresolved)
		}
	}
}

func TestFind_InaccessibleIsNotMissing(t *testing.T) {
	loop := filepath.Join(t.TempDir(), "loop")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	if !exists(loop) {
		t.Error("only a path that is certainly absent may be reported as missing")
	}
	if exists(loop + "-gone") {
		t.Error("an absent path must be reported as missing")
	}
}

func TestExpand_Tilde(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got := expand("~"); got != home {
		t.Errorf("expand(~) = %q, want %q", got, home)
	}
	want := filepath.Join(home, "foo", "bar")
	if got := expand("~/foo/bar"); got != want {
		t.Errorf("expand(~/foo/bar) = %q, want %q", got, want)
	}
	if got := expand("/abs/path"); got != "/abs/path" {
		t.Errorf("expand(/abs/path) = %q, want %q", got, "/abs/path")
	}
	if got := expand("~otheruser/foo"); got != "" {
		t.Errorf("expand(~otheruser/foo) = %q, want empty (unresolvable)", got)
	}
}

func TestFind_SourceSkipsVarExpansion(t *testing.T) {
	files := []inventory.File{{
		Path: "/fake/.zshrc",
		Items: []inventory.Item{
			{Kind: inventory.KindSource, Name: "$ZSH/oh-my-zsh.sh", Line: 1},
			{Kind: inventory.KindSource, Name: "relative/path.sh", Line: 2},
			{Kind: inventory.KindSource, Name: "$(pwd)/x", Line: 3},
		},
	}}
	if got := Find(files); len(got) != 0 {
		t.Errorf("expected no findings for non-literal source targets; got %+v", got)
	}
}

func TestFind_SourceMissing(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "real.sh")
	if err := os.WriteFile(existing, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "ghost.sh")

	files := []inventory.File{{
		Path: filepath.Join(dir, ".zshrc"),
		Items: []inventory.Item{
			{Kind: inventory.KindSource, Name: existing, Line: 1},
			{Kind: inventory.KindSource, Name: missing, Line: 2},
		},
	}}

	got := Find(files)
	want := []Finding{{
		File:   filepath.Join(dir, ".zshrc"),
		Line:   2,
		Kind:   inventory.KindSource,
		Name:   missing,
		Value:  missing,
		Reason: ReasonSourceMissing,
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestFind_SourceWithTildeExpanded(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	missing := "~/never-existed.sh"

	files := []inventory.File{{
		Path: filepath.Join(home, ".zshrc"),
		Items: []inventory.Item{
			{Kind: inventory.KindSource, Name: missing, Line: 5},
		},
	}}
	got := Find(files)
	if len(got) != 1 || got[0].Reason != ReasonSourceMissing || got[0].Name != missing {
		t.Errorf("expected one source-missing finding for %q; got %+v", missing, got)
	}
}

func TestFind_PathLikeExportMissing(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "sdk")
	if err := os.Mkdir(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "gone")

	files := []inventory.File{{
		Path: filepath.Join(dir, ".zshrc"),
		Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "JAVA_HOME", Line: 1, Value: existing},
			{Kind: inventory.KindExport, Name: "ANDROID_HOME", Line: 2, Value: missing},
			{Kind: inventory.KindAssign, Name: "GOROOT", Line: 3, Value: missing},
		},
	}}

	got := Find(files)
	want := []Finding{
		{File: filepath.Join(dir, ".zshrc"), Line: 2, Kind: inventory.KindExport, Name: "ANDROID_HOME", Value: missing, Reason: ReasonPathMissing},
		{File: filepath.Join(dir, ".zshrc"), Line: 3, Kind: inventory.KindAssign, Name: "GOROOT", Value: missing, Reason: ReasonPathMissing},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestFind_ListsFlagsHomeAndAliases(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.Mkdir(filepath.Join(home, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := []inventory.File{{
		Path: "/fake/.zshrc",
		Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "EDITOR", Line: 1, Value: "vim"},
			{Kind: inventory.KindExport, Name: "ZSH", Line: 2, Value: "$HOME/.oh-my-zsh"},
			{Kind: inventory.KindExport, Name: "PKG", Line: 3, Value: "~/lib:/gone/pkgconfig"},
			{Kind: inventory.KindExport, Name: "LDFLAGS", Line: 4, Value: "-L/usr/local/opt/icu4c/lib"},
			{Kind: inventory.KindAlias, Name: "proj", Line: 5, Value: "cd ~/code && ls"},
			{Kind: inventory.KindExport, Name: "EMPTY", Line: 6, Value: ""},
		},
	}}
	found := Find(files)
	got := make([]string, 0, len(found))
	for _, f := range found {
		got = append(got, f.Name+" "+f.Value)
	}
	want := []string{"ZSH $HOME/.oh-my-zsh", "PKG /gone/pkgconfig", "LDFLAGS /usr/local/opt/icu4c/lib", "proj ~/code"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestFind_SkipsDeferredListVars(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "gone")

	files := []inventory.File{{
		Path: "/fake/.zshrc",
		Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "PATH", Line: 1, Value: missing},
			{Kind: inventory.KindExport, Name: "DYLD_LIBRARY_PATH", Line: 2, Value: missing},
		},
	}}
	if got := Find(files); len(got) != 0 {
		t.Errorf("PATH-like vars should be skipped; got %+v", got)
	}
}

func TestFind_SkipsFunctionsAndPlainAliases(t *testing.T) {
	files := []inventory.File{{
		Path: "/fake/.zshrc",
		Items: []inventory.Item{
			{Kind: inventory.KindAlias, Name: "ll", Line: 1, Value: "ls -la"},
			{Kind: inventory.KindFunction, Name: "mkcd", Line: 2},
		},
	}}
	if got := Find(files); len(got) != 0 {
		t.Errorf("nothing path-like to check; got %+v", got)
	}
}

func TestFind_OrderPreserved(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "gone")

	files := []inventory.File{
		{
			Path: "/a/.zshenv",
			Items: []inventory.Item{
				{Kind: inventory.KindSource, Name: missing, Line: 10},
			},
		},
		{
			Path: "/b/.zshrc",
			Items: []inventory.Item{
				{Kind: inventory.KindExport, Name: "FOO", Line: 1, Value: missing},
				{Kind: inventory.KindSource, Name: missing, Line: 2},
			},
		},
	}
	got := Find(files)
	wantPaths := []string{"/a/.zshenv", "/b/.zshrc", "/b/.zshrc"}
	wantLines := []int{10, 1, 2}
	if len(got) != 3 {
		t.Fatalf("expected 3 findings; got %d (%+v)", len(got), got)
	}
	for i, f := range got {
		if f.File != wantPaths[i] || f.Line != wantLines[i] {
			t.Errorf("finding %d: got %s:%d, want %s:%d", i, f.File, f.Line, wantPaths[i], wantLines[i])
		}
	}
}

func TestExpand_HomeError(t *testing.T) {
	t.Setenv("HOME", "")
	if got := expand("~"); got != "" {
		t.Errorf("expand(~) with no HOME should return empty; got %q", got)
	}
	if got := expand("~/foo"); got != "" {
		t.Errorf("expand(~/foo) with no HOME should return empty; got %q", got)
	}
	if got := expand("$HOME"); got != "" {
		t.Errorf("expand($HOME) with no HOME should return empty; got %q", got)
	}
}

func TestCheck_UnknownKind(t *testing.T) {
	if got := check("/u/.zshrc", inventory.Item{Kind: "unknown", Name: "X", Line: 1}, nil); got != nil {
		t.Errorf("unknown kind: %+v", got)
	}
}

func TestFind_EmptyInput(t *testing.T) {
	if got := Find(nil); got != nil {
		t.Errorf("expected nil for nil input; got %+v", got)
	}
	if got := Find([]inventory.File{}); got != nil {
		t.Errorf("expected nil for empty input; got %+v", got)
	}
}

func TestFind_ResolvesUserVariables(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := []inventory.File{{
		Path: "/fake/.zshrc",
		Role: inventory.RoleCanonicalZsh,
		Items: []inventory.Item{
			{Kind: inventory.KindExport, Name: "BREW", Line: 1, Value: dir, TopLevel: true},
			{Kind: inventory.KindExport, Name: "OK", Line: 2, Value: "$BREW/real", TopLevel: true},
			{Kind: inventory.KindExport, Name: "GONE", Line: 3, Value: "${BREW}/gone", TopLevel: true},
			{Kind: inventory.KindExport, Name: "NESTED", Line: 4, Value: "$GONE/x", TopLevel: true},
			{Kind: inventory.KindExport, Name: "SELF", Line: 5, Value: "$SELF/x", TopLevel: true},
			{Kind: inventory.KindExport, Name: "UNKNOWN", Line: 6, Value: "$NOPE/x", TopLevel: true},
		},
	}}
	found := Find(files)
	got := make([]string, 0, len(found))
	for _, f := range found {
		got = append(got, f.Name+" "+f.Value)
	}
	want := []string{"GONE ${BREW}/gone", "NESTED $GONE/x"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if _, u := TargetsWith(inventory.KindExport, "$SELF/x", DefinedValues(files, false)); u != UsesVariable {
		t.Errorf("a self-referencing value stays unresolved; got %q", u)
	}
}

func parse(t *testing.T, path string, role inventory.Role, lines ...string) inventory.File {
	t.Helper()
	items, parsed, err := inventory.ParseLines(strings.NewReader(strings.Join(lines, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	return inventory.File{Path: path, Role: role, Items: items, Lines: parsed}
}

func TestFind_NoFalseAlarms(t *testing.T) {
	f := parse(t, "/z/.bashrc", inventory.RoleCanonicalBash,
		"export A=/usr; echo hi",
		"export B=/usr&&true",
		"alias logs='ls /tmp/*.log'",
		`alias aw="awk '/foo/ {print}'"`,
		"alias out='date > /gone/out.txt'",
		"if [ -f ~/gone.sh ]; then",
		"  . ~/gone.sh",
		"fi",
		"D=/gone",
		"[ -d /usr ] && D=/usr",
		"source $D/x",
	)
	for _, got := range Find([]inventory.File{f}) {
		if got.Name != "D" {
			t.Errorf("unexpected %+v", got)
		}
	}
}

func TestDefinedValues_PerShell(t *testing.T) {
	files := []inventory.File{
		parse(t, "/z/.zshrc", inventory.RoleCanonicalZsh, "D=/zsh"),
		parse(t, "/z/.bashrc", inventory.RoleCanonicalBash, "D=/bash", "E=1", "E=2"),
	}
	if z, b := DefinedValues(files, false), DefinedValues(files, true); z["D"] != "/zsh" || b["D"] != "/bash" || len(b) != 1 {
		t.Errorf("zsh %v, bash %v", z, b)
	}
}
