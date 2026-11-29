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
		"/home/u/.zshrc:1": "delete | export PAGER=less | replaced by /home/u/.zshrc:4",
		"/home/u/.zshrc:5": "delete | X=1 | replaced by /home/u/.zshrc:6",
		"/home/u/.zshrc:7": "delete | export EMPTY= | replaced by /home/u/.zshrc:8",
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
		"/home/u/.zlogin:1": "delete | export EDITOR=nvim | same as /home/u/.zprofile:1, which stays",
		"/home/u/.zshrc:3":  `delete | export ZSH="$HOME/.oh-my-zsh" | same as /home/u/.zshrc:1, which stays`,
		"/home/u/.zshrc:5":  "delete | export A=1 | same as /home/u/.zshrc:4, which stays",
		"/home/u/.zshrc:6":  "delete | export JAVA_HOME=/old | /home/u/.zshrc:8 stays: export JAVA_HOME=/new",
		"/home/u/.zshrc:9":  "delete function | mkcd() { | /home/u/.zshrc:12 stays",
		"/home/u/.zshrc:15": "delete | MULTI=( | /home/u/.zshrc:18 stays: MULTI=(b)",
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
			{Dir: "/brew", File: "/home/u/.zprofile", Line: 6, Exists: &yes},
			{Dir: "/twice", File: "/home/u/.zshrc", Line: 11, Exists: &yes},
			{Dir: "/twice", File: "/home/u/.zshrc", Line: 11, Exists: &yes},
		}}},
	}
	r := BuildWithLive(files, live)
	if !r.Live {
		t.Fatal("expected Live")
	}
	checkRows(t, r.Slow, map[string]string{
		"/home/u/.zshrc:1": `replace | export JAVA_HOME=$(/usr/libexec/java_home) | with export JAVA_HOME='/jdk/it'\''s'`,
	})
	wantPaths := []Finding{
		{Action: "remove", Where: "/home/u/.zshrc:10", Line: "export GONE=y", Note: "/usr/bin is already earlier in the list"},
		{Action: "delete", Where: "/home/u/.zshrc:5", Line: "source /home/u/.zprofile", Note: "loads /home/u/.zprofile a second time"},
		{Action: "check", Where: "/home/u/.zshrc:11", Note: "this line runs twice"},
		{Action: "remove", Where: "/home/u/.zshrc:9", Line: "echo $GONE", Note: "/gone does not exist"},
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
		"/home/u/.zshrc:2": "delete | export GOPATH=/a | /home/u/.zshrc:4 stays: export GOPATH=/b",
		"/home/u/.zshrc:8": "delete | export GONE=x | /home/u/.zshrc:10 stays: export GONE=y",
		"/home/u/.zshrc:6": "delete | export STALE=$(date) | /home/u/.zshrc:7 stays: export STALE=1",
	})
}

func TestBuild_KeepsTheActiveDefinition(t *testing.T) {
	files := parseFiles(t, "/home/u/.zprofile", "export EDITOR=nano\n", "/home/u/.zshrc", "export EDITOR=vim\necho $EDITOR\nexport EDITOR=ed\n")
	live := &Live{Trace: []model.TraceEntry{{File: "/home/u/.zprofile", Line: 1, Name: "EDITOR"}}}
	checkRows(t, BuildWithLive(files, live).Multiple, map[string]string{
		"/home/u/.zshrc:1": "delete | export EDITOR=vim | /home/u/.zprofile:1 stays: export EDITOR=nano",
		"/home/u/.zshrc:3": "delete | export EDITOR=ed | /home/u/.zprofile:1 stays: export EDITOR=nano",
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
		"\nLINES WITH NO EFFECT\n", "│ Action", "│ Note", "│ export A=1", "replaced by ~/.zshrc:2",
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
	for _, want := range []string{"PATH and slow startup not checked (--static)", "Nothing to clean up.", "WARNING: /home/u/.zshrc.backup could not be read (token too long)"} {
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
		"<th>Action</th><th>Where</th><th>Line</th><th>Note</th>", `<td class="note">~/.zshrc:3 stays</td>`, "export A=&lt;1&gt;", "~/.x could not be read",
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
		dir + "/.zshrc:2": "fix or delete | export JAVA_HOME=" + dir + "/old-jdk | " + dir + "/old-jdk does not exist",
	})
}
