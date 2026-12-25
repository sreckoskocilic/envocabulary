package report

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/sreckoskocilic/envocabulary/internal/inventory"
	"github.com/sreckoskocilic/envocabulary/internal/model"
	"github.com/sreckoskocilic/envocabulary/internal/pathentry"
)

func parseFiles(t *testing.T, srcs ...string) []inventory.File {
	t.Helper()
	files := make([]inventory.File, 0, len(srcs)/2)
	for i := 0; i < len(srcs); i += 2 {
		items, lines, err := inventory.ParseLines(strings.NewReader(srcs[i+1]))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, inventory.File{Path: srcs[i], Role: inventory.RoleCanonicalZsh, Items: items, Lines: lines})
	}
	return files
}

func rows(found []Finding) map[string]string {
	m := map[string]string{}
	for _, f := range found {
		m[f.Where] = f.Action + " | " + f.Line + " | " + f.Note
	}
	return m
}

func checkRows(t *testing.T, found []Finding, want map[string]string) {
	t.Helper()
	got := rows(found)
	if len(got) != len(want) {
		t.Errorf("got %d rows, want %d: %+v", len(got), len(want), found)
	}
	for where, w := range want {
		if got[where] != w {
			t.Errorf("%s:\n got %q\nwant %q", where, got[where], w)
		}
	}
}

func TestBuild_NoEffect(t *testing.T) {
	r := Build(parseFiles(t, "/home/u/.zshrc", strings.Join([]string{
		"export PAGER=less",
		"export LESS=-R",
		"# comment",
		"export PAGER=more",
		"X=1",
		"X=2",
		"export EMPTY=",
		"export EMPTY=",
	}, "\n")))
	checkRows(t, r.NoEffect, map[string]string{
		"/home/u/.zshrc:1": "delete | export PAGER=less | PAGER is replaced by /home/u/.zshrc:4",
		"/home/u/.zshrc:5": "delete | X=1 | X is replaced by /home/u/.zshrc:6",
		"/home/u/.zshrc:7": "delete | export EMPTY= | EMPTY is replaced by /home/u/.zshrc:8",
	})
	if len(r.Multiple) != 0 {
		t.Errorf("nothing left to review; got %+v", r.Multiple)
	}
}

func TestBuild_Multiple(t *testing.T) {
	files := parseFiles(t,
		"/home/u/.zprofile", "export EDITOR=nvim\n",
		"/home/u/.zlogin", "export EDITOR=nvim\n",
		"/home/u/.zshrc", strings.Join([]string{
			`export ZSH="$HOME/.oh-my-zsh"`,
			"source $ZSH/oh-my-zsh.sh",
			`export ZSH="$HOME/.oh-my-zsh"`,
			"export A=1 && echo hi",
			"export A=1",
			"export JAVA_HOME=/old",
			"echo $JAVA_HOME",
			"export JAVA_HOME=/new",
			"mkcd() {",
			"  :",
			"}",
			"mkcd() {",
			"  :",
			"}",
			"MULTI=(",
			"a",
			")",
			"MULTI=(b)",
		}, "\n"),
	)
	r := Build(files)
	checkRows(t, r.Multiple, map[string]string{
		"/home/u/.zprofile:1": "check | export EDITOR=nvim | /home/u/.zlogin:1 is active: export EDITOR=nvim",
		"/home/u/.zshrc:1":    `check | export ZSH="$HOME/.oh-my-zsh" | /home/u/.zshrc:3 is active: export ZSH="$HOME/.oh-my-zsh"`,
		"/home/u/.zshrc:4":    "check | export A=1 && echo hi | /home/u/.zshrc:5 is active: export A=1",
		"/home/u/.zshrc:6":    "check | export JAVA_HOME=/old | /home/u/.zshrc:8 is active: export JAVA_HOME=/new",
		"/home/u/.zshrc:9":    "check | mkcd() { | /home/u/.zshrc:12 is active",
		"/home/u/.zshrc:15":   "check | MULTI=( | /home/u/.zshrc:18 is active: MULTI=(b)",
	})
	if len(r.NoEffect) != 0 {
		t.Errorf("no-effect = %+v", r.NoEffect)
	}
}

func TestBuildWithLive(t *testing.T) {
	no, yes := false, true
	files := parseFiles(t,
		"/home/u/.zprofile", "eval x\n",
		"/home/u/.zshrc", strings.Join([]string{
			"export JAVA_HOME=$(/usr/libexec/java_home)",
			"export GOPATH=/a",
			"echo $GOPATH",
			"export GOPATH=/b",
			"source /home/u/.zprofile",
			"export STALE=$(date)",
			"export STALE=1",
			"export GONE=x",
			"echo $GONE",
			"export GONE=y",
		}, "\n"),
	)
	live := &Live{
		Env: map[string]string{"JAVA_HOME": "/jdk/it's", "GOPATH": "/b", "STALE": "1"},
		Trace: []model.TraceEntry{
			{File: "/home/u/.zshrc", Line: 1, Name: "JAVA_HOME"},
			{File: "/home/u/.zshrc", Line: 4, Name: "GOPATH"},
			{File: "/home/u/.zshrc", Line: 7, Name: "STALE"},
		},
		Paths: []pathentry.VarBreakdown{{Name: "INFOPATH", Entries: []pathentry.Entry{
			{Dir: "/brew", File: "/home/u/.zprofile", Line: 6, Exists: &yes},
			{Dir: "/usr/bin", Exists: &yes},
			{Dir: "/gone", File: "/home/u/.zshrc", Line: 9, Exists: &no},
			{Dir: "/usr/bin", File: "/home/u/.zshrc", Line: 10, Exists: &yes},
			{Dir: "/omz", Exists: &no},
			{Dir: "/sys", File: "/etc/paths.d/x", Line: 1, Exists: &no},
			{Dir: "/omzf", File: "/home/u/.oh-my-zsh/oh-my-zsh.sh", Line: 76, Exists: &no},
			{Dir: "/brew", File: "/home/u/.zprofile", Line: 6, Exists: &yes},
			{Dir: "/twice", File: "/home/u/.zshrc", Line: 11, Exists: &yes},
			{Dir: "/twice", File: "/home/u/.zshrc", Line: 11, Exists: &yes},
		}}},
	}
	r := BuildWithLive(files, live)
	if !r.Live {
		t.Fatal("expected Live")
	}
	wantPaths := []Finding{
		{Action: "check", Where: "/home/u/.zshrc:10", Line: "export GONE=y", Note: "/usr/bin: already earlier in the list"},
		{Action: "check", Where: "/home/u/.zshrc:5", Line: "source /home/u/.zprofile", Note: "loads /home/u/.zprofile a second time in a login shell; other shells may need this line"},
		{Action: "check", Where: "/home/u/.zshrc:11", Note: "this line runs twice"},
		{Action: "check", Where: "/home/u/.zshrc:9", Line: "echo $GONE", Note: "/gone: does not exist; it can go if you no longer need it"},
	}
	if len(r.Paths) != len(wantPaths) {
		t.Fatalf("paths = %+v", r.Paths)
	}
	for i := range wantPaths {
		if r.Paths[i] != wantPaths[i] {
			t.Errorf("paths[%d] = %+v\nwant %+v", i, r.Paths[i], wantPaths[i])
		}
	}
	checkRows(t, r.Multiple, map[string]string{
		"/home/u/.zshrc:2": "check | export GOPATH=/a | /home/u/.zshrc:4 is active: export GOPATH=/b",
		"/home/u/.zshrc:8": "check | export GONE=x | /home/u/.zshrc:10 is active: export GONE=y",
		"/home/u/.zshrc:6": "check | export STALE=$(date) | /home/u/.zshrc:7 is active: export STALE=1",
	})
}

func TestBuild_KeepsTheActiveDefinition(t *testing.T) {
	files := parseFiles(t, "/home/u/.zprofile", "export EDITOR=nano\n", "/home/u/.zshrc", "export EDITOR=vim\necho $EDITOR\nexport EDITOR=ed\n")
	live := &Live{Trace: []model.TraceEntry{{File: "/home/u/.zprofile", Line: 1, Name: "EDITOR"}}}
	checkRows(t, BuildWithLive(files, live).Multiple, map[string]string{
		"/home/u/.zshrc:1": "check | export EDITOR=vim | /home/u/.zprofile:1 is active: export EDITOR=nano",
		"/home/u/.zshrc:3": "check | export EDITOR=ed | /home/u/.zprofile:1 is active: export EDITOR=nano",
	})
}

func TestSourcedTwice(t *testing.T) {
	files := parseFiles(t,
		"/home/u/.zshrc", "source ~/.zprofile\n. $HOME/.zshenv\nsource ${HOME}/.zshrc\nsource ~/other.zsh\nsource ~/.zlogout\n",
		"/home/u/.zprofile", "",
		"/home/u/.zshenv", "",
		"/home/u/.zlogout", "",
	)
	files = append(files, inventory.File{
		Path: "/home/u/.bash_profile", Role: inventory.RoleCanonicalBash,
		Items: []inventory.Item{{Kind: inventory.KindSource, Name: "~/.bashrc", Line: 1}},
	})
	got := sourcedTwice(files, "/home/u")
	want := map[string]sourceLine{
		"/home/u/.zprofile": {"/home/u/.zshrc", 1},
		"/home/u/.zshenv":   {"/home/u/.zshrc", 2},
	}
	if len(got) != len(want) {
		t.Errorf("got %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %+v, want %+v", k, got[k], v)
		}
	}
	if expandHome("~/x", "") != "~/x" {
		t.Error("no home, no expansion")
	}
}

func TestWriteText_FourBoxes(t *testing.T) {
	r := Report{
		Live:     true,
		NoEffect: []Finding{{Action: "delete", Where: "~/.zshrc:1", Line: "export A=1", Note: "replaced by ~/.zshrc:2"}},
	}
	var buf bytes.Buffer
	if err := WriteText(&buf, r); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"\nLINES WITH NO EFFECT\n", "│ Action", "│ Line/Item", "│ Note", "│ export A=1", "replaced by ~/.zshrc:2",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	for _, skipped := range []string{"\nPATH\n", "SLOW AT STARTUP", "DEFINED MORE", "Nothing found"} {
		if strings.Contains(out, skipped) {
			t.Errorf("empty boxes are not printed, found %q:\n%s", skipped, out)
		}
	}
}

func TestWriteText_StaticAndUnreadable(t *testing.T) {
	r := Build([]inventory.File{{Path: "/home/u/.zshrc.backup", Role: inventory.RoleOrphan, Err: errors.New("token too long")}})
	var buf bytes.Buffer
	if err := WriteText(&buf, r); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"PATH not checked (--static)", "Nothing to clean up.", "WARNING: /home/u/.zshrc.backup could not be read (token too long)"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, " — ") {
		t.Errorf("no boxes when nothing is found:\n%s", out)
	}
}

func TestWriteHTML(t *testing.T) {
	r := Report{
		Live:       true,
		Multiple:   []Finding{{Action: "delete", Where: "~/.zshrc:1", Line: "export A=<1>", Note: "~/.zshrc:3 stays"}},
		Unreadable: []UnreadableFile{{Path: "~/.x", Reason: "denied"}},
	}
	var buf bytes.Buffer
	if err := WriteHTML(&buf, r); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"<!DOCTYPE html>", "envocabulary report", "Defined more than once",
		"<th>Action</th><th>Where</th><th>Line/Item</th><th>Note</th>", `<td class="note">~/.zshrc:3 stays</td>`, "export A=&lt;1&gt;", "~/.x could not be read",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("html misses %q", want)
		}
	}
	buf.Reset()
	if err := WriteHTML(&buf, Report{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Nothing to clean up.") || !strings.Contains(buf.String(), "not checked (--static)") || strings.Contains(buf.String(), "<section") {
		t.Errorf("empty static html:\n%s", buf.String())
	}
}

func TestTildePath(t *testing.T) {
	cases := []struct{ in, home, want string }{
		{"/home/u/.zshrc", "/home/u", "~/.zshrc"},
		{"/home/u", "/home/u", "~"},
		{"/home/user2/.zshrc", "/home/u", "/home/user2/.zshrc"},
		{"/some/path", "", "/some/path"},
	}
	for _, tc := range cases {
		if got := tildePath(tc.in, tc.home); got != tc.want {
			t.Errorf("tildePath(%q, %q) = %q, want %q", tc.in, tc.home, got, tc.want)
		}
	}
}

func TestWriteTableWrapsToWidth(t *testing.T) {
	var buf bytes.Buffer
	writeTable(&buf, 40, []string{"A", "B"}, [][]string{
		{"short", "a fairly long cell that has to wrap across several lines"},
		{"x", "unbreakableunbreakableunbreakableunbreakable\nsecond line"},
	})
	for i, line := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
		if n := len([]rune(line)); n > 40 {
			t.Errorf("line %d is %d wide: %q", i, n, line)
		}
	}
	for _, want := range []string{"┌", "┼", "└", "second line", "short"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("table misses %q:\n%s", want, buf.String())
		}
	}
}

func TestTerminalWidth(t *testing.T) {
	t.Setenv("COLUMNS", "77")
	if got := terminalWidth(&bytes.Buffer{}); got != 77 {
		t.Errorf("COLUMNS ignored: %d", got)
	}
	t.Setenv("COLUMNS", "")
	if got := terminalWidth(&bytes.Buffer{}); got != defaultWidth {
		t.Errorf("default width = %d", got)
	}
	f, err := os.CreateTemp(t.TempDir(), "w")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if got := terminalWidth(f); got != defaultWidth {
		t.Errorf("a regular file is not a terminal; got %d", got)
	}
}

func TestBuild_MissingFiles(t *testing.T) {
	dir := t.TempDir()
	files := parseFiles(t,
		dir+"/.zshrc", "source "+dir+"/gone.zsh\nexport JAVA_HOME="+dir+"/old-jdk\nexport OK="+dir+"\n",
	)
	files = append(files, inventory.File{
		Path: dir + "/.zshrc.bak", Role: inventory.RoleOrphan,
		Items: []inventory.Item{{Kind: inventory.KindSource, Name: dir + "/also-gone", Line: 1}},
	})
	checkRows(t, Build(files).Missing, map[string]string{
		dir + "/.zshrc:1": "delete | source " + dir + "/gone.zsh | " + dir + "/gone.zsh does not exist",
		dir + "/.zshrc:2": "check | export JAVA_HOME=" + dir + "/old-jdk | " + dir + "/old-jdk does not exist",
	})
}

func TestBuild_NotChecked(t *testing.T) {
	dir := t.TempDir()
	extra := dir + "/extra.zsh"
	if err := os.WriteFile(extra, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	files := parseFiles(t, dir+"/.zshrc", strings.Join([]string{
		"# comment",
		`export LDFLAGS="-L/usr/local/opt/icu4c/lib"`,
		`export ZSH="$HOME/.oh-my-zsh"`,
		"export PKG_CONFIG_PATH=/a/lib:/b/lib",
		"export REL=foo/bar",
		"export URL=https://example.com/x",
		"export OK=/usr/bin",
		"export EDITOR=vim",
		"export A=1 B=2",
		"export PATH=$PATH:/x",
		"fpath=(/a $fpath)",
		"alias proj='cd ~/code'",
		"alias ll='ls -la'",
		"source $ZSH/init.sh",
		"source relative.zsh",
		"source " + extra,
		"source " + dir + "/gone.zsh",
		`eval "$(brew shellenv)"`,
		"[ -f ~/x ] && . ~/x",
		"typeset -gx FOO=1",
		"typeset -U path",
		"arr+=(x)",
		"export FOO",
		"f() {",
		"  typeset x=1",
		"}",
		"cat <<EOF",
		"export INSIDE=$(nope)/x",
		"EOF",
		"echo hi",
	}, "\n"))
	r := Build(files)
	got := map[string]string{}
	for _, f := range r.Unchecked {
		got[strings.TrimPrefix(f.Where, dir+"/.zshrc:")] = f.Note
	}
	want := map[string]string{
		"5":  noteUnresolved,
		"9":  "multiple assignments",
		"11": noteArrayForm,
		"15": noteUnresolved,
		"16": "sourced file",
		"18": "eval",
		"20": notUnderstood,
		"22": notUnderstood,
	}
	if len(got) != len(want) {
		t.Errorf("got %d rows: %v", len(got), got)
	}
	for line, note := range want {
		if got[line] != note {
			t.Errorf("line %s: got %q, want %q", line, got[line], note)
		}
	}
	for _, f := range r.Unchecked {
		want := "check"
		if f.Note == noteThirdParty || f.Note == noteArrayForm {
			want = "skipped"
		}
		if f.Action != want {
			t.Errorf("%s: action %q, want %q", f.Where, f.Action, want)
		}
	}
	missing := map[string]bool{}
	for _, f := range r.Missing {
		missing[strings.TrimPrefix(f.Where, dir+"/.zshrc:")+" "+f.Note] = true
	}
	for _, w := range []string{
		"2 /usr/local/opt/icu4c/lib does not exist",
		"4 /a/lib does not exist",
		"4 /b/lib does not exist",
		"17 " + dir + "/gone.zsh does not exist",
		"14 $ZSH/init.sh does not exist",
	} {
		if !missing[w] {
			t.Errorf("missing files should have %q; got %v", w, missing)
		}
	}
}

func TestCleanMessage(t *testing.T) {
	if cleanMessage(Report{}) != "Nothing to clean up." {
		t.Error(cleanMessage(Report{}))
	}
	r := Report{Unchecked: []Finding{{Action: "check", Where: "~/.zshrc:1", Line: "eval x", Note: "n"}}}
	var buf bytes.Buffer
	if err := WriteText(&buf, r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "NOT CHECKED") || !strings.Contains(buf.String(), "Nothing to clean up in the lines that were checked.") {
		t.Errorf("text:\n%s", buf.String())
	}
	buf.Reset()
	if err := WriteHTML(&buf, r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `<section class="info">`) || !strings.Contains(buf.String(), "lines that were checked") {
		t.Errorf("html misses the not-checked section")
	}
}

func TestSourceGap(t *testing.T) {
	vars := map[string]string{"ZSH": "/home/u/.oh-my-zsh", "HOME": "/nope"}
	cases := map[string]string{
		"$ZSH/oh-my-zsh.sh":      noteThirdParty,
		"${ZSH}/lib/x.zsh":       noteThirdParty,
		"/opt/homebrew/etc/x.sh": noteThirdParty,
		"$UNKNOWN/x.sh":          noteUnresolved,
		"/definitely/gone.zsh":   "",
	}
	for target, want := range cases {
		if got := sourceGap(target, nil, vars); got != want {
			t.Errorf("sourceGap(%q) = %q, want %q", target, got, want)
		}
	}
}

func TestShorten(t *testing.T) {
	long := strings.Repeat("a", 70)
	if got := shorten(long, 60); len([]rune(got)) != 60 || !strings.HasSuffix(got, "…") {
		t.Errorf("shorten = %q", got)
	}
	if got := shorten("short", 60); got != "short" {
		t.Errorf("shorten = %q", got)
	}
	r := Report{Unchecked: []Finding{{Action: "check", Where: "~/.zshrc:1", Line: long, Note: "eval"}}}
	var buf bytes.Buffer
	if err := WriteText(&buf, r); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), long) || !strings.Contains(buf.String(), "…") {
		t.Errorf("long line not shortened:\n%s", buf.String())
	}
}

func TestThirdPartyItem(t *testing.T) {
	files := parseFiles(t, "/home/u/.zshrc", "ZSH=/home/u/.oh-my-zsh\nsource $ZSH/oh-my-zsh.sh\n[ -f /opt/homebrew/etc/x.sh ] && . /opt/homebrew/etc/x.sh\n")
	got := map[string]string{}
	for _, f := range uncheckedLines(files, nil, "/home/u", false) {
		got[f.Where] = f.Action + " | " + f.Line + " | " + f.Note
	}
	want := map[string]string{
		"~/.zshrc:2": "skipped | ~/.oh-my-zsh/oh-my-zsh.sh | third-party",
		"~/.zshrc:3": "skipped | /opt/homebrew/etc/x.sh | third-party",
	}
	for where, w := range want {
		if got[where] != w {
			t.Errorf("%s = %q, want %q", where, got[where], w)
		}
	}
	if thirdPartyItem("relative.zsh", nil, "") != "relative.zsh" {
		t.Error("an unresolvable target is shown as written")
	}
}

func TestNotChecked_ArrayCoveredByTrace(t *testing.T) {
	files := parseFiles(t, "/home/u/.zshrc", "fpath=(/a $fpath)\ninfopath=(/b)\n")
	notes := func(live bool) []string {
		found := uncheckedLines(files, nil, "", live)
		out := make([]string, 0, len(found))
		for _, f := range found {
			out = append(out, f.Line)
		}
		return out
	}
	if got := notes(false); len(got) != 2 {
		t.Errorf("static: both arrays are not checked; got %v", got)
	}
	if got := notes(true); len(got) != 1 || got[0] != "infopath=(/b)" {
		t.Errorf("live: fpath is traced, infopath is not a zsh tied array; got %v", got)
	}
}

func TestBuild_AccumulatingVarIsNotADuplicate(t *testing.T) {
	r := Build(parseFiles(t, "/home/u/.zshrc", "export FOO=1\nexport FOO=\"$FOO:2\"\nfpath=(/a $fpath)\nfpath=(/b $fpath)\n"))
	if len(r.NoEffect) != 0 || len(r.Multiple) != 0 {
		t.Errorf("extending a variable is not redefining it: no-effect %+v, multiple %+v", r.NoEffect, r.Multiple)
	}
}

func TestBuild_RepeatedEvals(t *testing.T) {
	g := `eval "$(brew shellenv)"`
	files := parseFiles(t,
		"/home/u/.zprofile", strings.Join([]string{g, "", "# again", g, "export X=1", g, "if true; then", "  " + g, "fi"}, "\n"),
		"/home/u/.zshrc", g+"\n[ -x /b ] && "+g+"\n",
	)
	checkRows(t, Build(files).Multiple, map[string]string{
		"/home/u/.zprofile:4": "check | " + g + " | same eval as /home/u/.zprofile:1",
		"/home/u/.zprofile:6": "check | " + g + " | same eval as /home/u/.zprofile:4",
		"/home/u/.zprofile:8": "check | " + g + " | same eval as /home/u/.zprofile:6",
		"/home/u/.zshrc:1":    "check | " + g + " | same eval as /home/u/.zprofile:8",
		"/home/u/.zshrc:2":    "check | [ -x /b ] && " + g + " | same eval as /home/u/.zshrc:1",
	})
}

func TestBuild_EvalOverrides(t *testing.T) {
	g := `eval "$(brew shellenv)"`
	files := parseFiles(t,
		"/home/u/.zprofile", strings.Join([]string{
			"export HOMEBREW_PREFIX=/old",
			g,
			"export HOMEBREW_CELLAR=/mine",
			"export UNTOUCHED=1",
			"echo $HOMEBREW_REPOSITORY",
			"export HOMEBREW_REPOSITORY=/r",
			`export HOMEBREW_NO=$HOMEBREW_NO:x`,
		}, "\n"),
		"/home/u/.zshrc", "export HOMEBREW_CELLAR=/c2\n"+g+"\n",
	)
	files = append(files, inventory.File{
		Path: "/home/u/.bashrc", Role: inventory.RoleCanonicalBash,
		Items: []inventory.Item{{Kind: inventory.KindExport, Name: "HOMEBREW_PREFIX", Line: 1, Value: "/x", TopLevel: true}},
		Lines: []string{"export HOMEBREW_PREFIX=/x"},
	})
	trace := []model.TraceEntry{
		{File: "/home/u/.zprofile", Line: 2, Name: "HOMEBREW_PREFIX"},
		{File: "/home/u/.zprofile", Line: 2, Name: "HOMEBREW_CELLAR"},
		{File: "/home/u/.zprofile", Line: 2, Name: "HOMEBREW_REPOSITORY"},
		{File: "/home/u/.zprofile", Line: 2, Name: "HOMEBREW_NO"},
		{File: "/home/u/.zprofile", Line: 2, Name: "PATH"},
		{File: "/home/u/.zprofile", Line: 6, Name: "HOMEBREW_REPOSITORY"},
		{File: "/home/u/.zshrc", Line: 1, Name: "HOMEBREW_CELLAR"},
		{File: "/home/u/.zshrc", Line: 2, Name: "HOMEBREW_CELLAR"},
		{File: "/home/u/.zshrc", Line: 2, Name: "HOMEBREW_PREFIX"},
	}
	r := BuildWithLive(files, &Live{Trace: trace})
	if len(r.NoEffect) != 0 {
		t.Errorf("an eval may read what it replaces; got %+v", r.NoEffect)
	}
	got := rows(r.Multiple)
	if got["/home/u/.zprofile:3"] != "check | export HOMEBREW_CELLAR=/mine | eval at /home/u/.zshrc:2 sets it later and wins" {
		t.Errorf("zprofile:3 = %q", got["/home/u/.zprofile:3"])
	}
	if got["/home/u/.zprofile:6"] != "check | export HOMEBREW_REPOSITORY=/r | also set by eval at /home/u/.zprofile:2; this line wins" {
		t.Errorf("zprofile:6 = %q", got["/home/u/.zprofile:6"])
	}
	for _, where := range []string{"/home/u/.zprofile:4", "/home/u/.zprofile:7", "/home/u/.bashrc:1"} {
		if _, ok := got[where]; ok {
			t.Errorf("%s should not be reported: %q", where, got[where])
		}
	}
	for _, f := range r.Unchecked {
		if f.Note == "eval" {
			t.Errorf("a traced eval is checked: %+v", f)
		}
	}
	if !strings.Contains(rows(Build(files).Unchecked)["/home/u/.zprofile:2"], "eval") {
		t.Error("without a trace the eval stays not checked")
	}
}

func TestAliasCommand(t *testing.T) {
	cases := map[string]string{
		"kubectl":              "kubectl",
		"ls -la":               "ls",
		"sudo git status":      "git",
		"sudo -u postgres ls":  "ls",
		"sudo -Eu root id":     "id",
		"sudo --user root id":  "",
		"command -p ls":        "ls",
		"env -u FOO tool":      "tool",
		"EDITOR=vim nvim":      "nvim",
		"env FOO=1 tool":       "tool",
		"noglob command curl":  "curl",
		"cd ~/x && ls":         "cd",
		"/opt/bin/x":           "",
		"$HOME/bin/x":          "",
		"$(brew --prefix)/bin": "",
		"":                     "",
	}
	for in, want := range cases {
		if got := aliasCommand(in); got != want {
			t.Errorf("aliasCommand(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMissingCommands(t *testing.T) {
	files := parseFiles(t, "/home/u/.zshrc", "alias k=kubectl\nalias ll='ls -la'\nalias x=unknown-to-shell\n")
	files = append(files, inventory.File{
		Path: "/home/u/.bashrc", Role: inventory.RoleCanonicalBash,
		Items: []inventory.Item{{Kind: inventory.KindAlias, Name: "b", Line: 1, Value: "bashonly"}},
	})
	if got := AliasCommands(files, inventory.RoleCanonicalZsh); strings.Join(got, " ") != "kubectl ls unknown-to-shell" {
		t.Errorf("AliasCommands = %v", got)
	}
	live := &Live{Role: inventory.RoleCanonicalZsh, Commands: map[string]string{"kubectl": "none", "ls": "command", "bashonly": "none"}}
	r := BuildWithLive(files, live)
	checkRows(t, r.Missing, map[string]string{
		"/home/u/.zshrc:1": "check | alias k=kubectl | kubectl: command not found",
	})
}

func TestBuild_SourceDeletedOnlyWhenPlain(t *testing.T) {
	r := Build(parseFiles(t, "/h/.zshrc", strings.Join([]string{
		"source /gone/a", ". '/gone/b' # old", "source /gone/c || true", "source /gone/d", "echo $?",
		"D=/gone", "source $D/e", "f() {", "source /gone/g", "}",
	}, "\n")))
	got := map[string]string{}
	for _, f := range r.Missing {
		got[strings.TrimPrefix(f.Where, "/h/.zshrc:")] = f.Action
	}
	for line, want := range map[string]string{"1": "delete", "2": "delete", "3": "check", "4": "check", "7": "check", "9": "check"} {
		if got[line] != want {
			t.Errorf("line %s: %q, want %q", line, got[line], want)
		}
	}
}

func TestSurvives(t *testing.T) {
	c := &pathCollector{lines: map[string][]string{"/u/.zshrc": {
		`export PATH="$HOME/bin:$PATH"`, "if true; then", `export PATH="$HOME/bin:$PATH"`, "fi", `export PATH="$PATH:$HOME/bin"`,
	}}}
	at := func(file string, line int) pathentry.Entry { return pathentry.Entry{File: file, Line: line} }
	for _, tc := range []struct {
		why           string
		kept, dropped pathentry.Entry
		want          bool
	}{
		{"added earlier at top level", at("/u/.zshrc", 1), at("/u/.zshrc", 5), true},
		{"added later", at("/u/.zshrc", 5), at("/u/.zshrc", 1), false},
		{"added inside a block", at("/u/.zshrc", 3), at("/u/.zshrc", 5), false},
		{"added by another file", at("/u/.zprofile", 1), at("/u/.zshrc", 5), false},
	} {
		if got := c.survives(tc.kept, tc.dropped); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.why, got, tc.want)
		}
	}
}

func TestWithoutDirs(t *testing.T) {
	cases := []struct {
		line, dir, want string
		ok              bool
	}{
		{`export PATH="$HOME/bin:/gone:$PATH" # x`, "/gone", `export PATH="$HOME/bin:$PATH" # x`, true},
		{"PATH=$PATH:~/gone", "/h/gone", "", true},
		{`PATH="$PATH:~/gone"`, "/h/gone", "", false},
		{"PATH=/gone", "/gone", "", false},
		{"PATH=/gone:/a:/gone", "/gone", "", false},
		{`PATH="/gone${PATH:+:$PATH}"`, "/gone", "", false},
		{"PATH=$X:/a:$PATH", "/gone", "", false},
		{"  PATH=/gone:$PATH", "/gone", "", false},
		{"path=(/gone $path)", "/gone", "", false},
	}
	for _, tc := range cases {
		if got, ok := withoutDirs([]string{tc.line}, 1, []string{tc.dir}, "/h"); got != tc.want || ok != tc.ok {
			t.Errorf("%q: got %q, %v", tc.line, got, ok)
		}
	}
}

func TestMask(t *testing.T) {
	for in, want := range map[string]string{
		`export GITHUB_TOKEN="a b" X=1`:           "export GITHUB_TOKEN=[hidden] X=1",
		"export NOTE=ghp_abcdefgh1234":            "export NOTE=[hidden]",
		"alias c='curl -H \"Bearer abcdefghij\"'": "alias c='curl -H \"Bearer [hidden]\"'",
		"export DB=postgres://me:pw@host/db":      "export DB=postgres://me:[hidden]@host/db",
		"export EDITOR=vim":                       "export EDITOR=vim",
	} {
		if got := mask(in); got != want {
			t.Errorf("mask(%q) = %q, want %q", in, got, want)
		}
	}
	r := Build(parseFiles(t, "/h/.zshrc", "export API_KEY=one\necho\nexport API_KEY=two\n"))
	if out := r.Multiple[0].Line + r.Multiple[0].Note; strings.Contains(out, "one") || strings.Contains(out, "two") {
		t.Errorf("secret shown: %s", out)
	}
}
