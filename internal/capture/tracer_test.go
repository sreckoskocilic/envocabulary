package capture

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sreckoskocilic/envocabulary/internal/model"
)

var startupFile = map[string]string{"zsh": ".zshrc", "bash": ".bash_profile"}

func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "envocabulary-test-home")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Unsetenv("ZDOTDIR")
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

func hasShell(t *testing.T, shell string) bool {
	t.Helper()
	_, err := exec.LookPath(shell)
	if err != nil && os.Getenv("CI") != "" {
		t.Fatalf("CI must have %s", shell)
	}
	return err == nil
}

func needShell(t *testing.T, shell string) {
	t.Helper()
	if !hasShell(t, shell) {
		t.Skip(shell + " not installed")
	}
}

func startupHome(t *testing.T, shell, rc string) {
	t.Helper()
	needShell(t, shell)
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, startupFile[shell]), []byte(rc), 0o600); err != nil {
		t.Fatal(err)
	}
}

func shellTracer(t *testing.T, shell string) Tracer {
	t.Helper()
	tracer, err := TracerForShell(shell)
	if err != nil {
		t.Fatal(err)
	}
	return tracer
}

func setDuration(t *testing.T, d *time.Duration, v time.Duration) {
	t.Helper()
	orig := *d
	t.Cleanup(func() { *d = orig })
	*d = v
}

type fakeTracer struct {
	output string
	err    error
}

func (f fakeTracer) RawTrace() (string, error) {
	return f.output, f.err
}

func TestTracedStartupWith_ParsesOutput(t *testing.T) {
	raw := strings.Join([]string{
		"+/u/.zprofile:5> > export EDITOR=vim",
		"+/u/.zshrc:12> > FOO=bar",
		"+/u/.zshrc:20> > export EDITOR=nvim",
		"some non-trace noise",
		"",
	}, "\n")

	got, err := TracedStartupWith(fakeTracer{output: raw})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 entries, got %d: %+v", len(got), got)
	}
	wantNames := []string{"EDITOR", "FOO", "EDITOR"}
	for i, e := range got {
		if e.Name != wantNames[i] {
			t.Errorf("entry %d: name=%q, want %q", i, e.Name, wantNames[i])
		}
	}
	if got[2].File != "/u/.zshrc" || got[2].Line != 20 {
		t.Errorf("last EDITOR writer: got %s:%d, want /u/.zshrc:20", got[2].File, got[2].Line)
	}
}

func TestTracedStartupWith_PropagatesError(t *testing.T) {
	want := errors.New("tracer boom")
	_, err := TracedStartupWith(fakeTracer{err: want})
	if !errors.Is(err, want) {
		t.Errorf("expected wrapped tracer error; got %v", err)
	}
}

func TestTracedStartupWith_EmptyOutputIsValid(t *testing.T) {
	got, err := TracedStartupWith(fakeTracer{output: ""})
	if err != nil {
		t.Fatalf("empty output should not error; got %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected no entries, got %+v", got)
	}
}

func TestTracedStartupWith_AllNoiseProducesNoEntries(t *testing.T) {
	raw := "random log line\nanother line\nno trace prefix here\n"
	got, err := TracedStartupWith(fakeTracer{output: raw})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("expected zero entries from non-trace input; got %+v", got)
	}
}

func TestEnvWithPS4_InjectsPS4ZshFormat(t *testing.T) {
	t.Setenv("PS4", "OLD")
	t.Setenv("FOO_TEST_VAR", "marker")

	got := buildEnvNoBaseline("+%x:%I> ")

	var ps4Count, fooCount int
	for _, kv := range got {
		switch {
		case strings.HasPrefix(kv, "PS4="):
			ps4Count++
			if kv != "PS4=+%x:%I> " {
				t.Errorf("PS4 = %q, want %q", kv, "PS4=+%x:%I> ")
			}
		case strings.HasPrefix(kv, "FOO_TEST_VAR="):
			fooCount++
		}
	}
	if ps4Count != 1 {
		t.Errorf("expected exactly 1 PS4 entry, got %d", ps4Count)
	}
	if fooCount != 1 {
		t.Errorf("expected FOO_TEST_VAR to be preserved exactly once; got %d", fooCount)
	}
}

func TestEnvWithPS4_InjectsBashFormat(t *testing.T) {
	got := buildEnvNoBaseline("+${BASH_SOURCE}:${LINENO}> ")
	hasBashPS4 := false
	for _, kv := range got {
		if kv == "PS4=+${BASH_SOURCE}:${LINENO}> " {
			hasBashPS4 = true
		}
	}
	if !hasBashPS4 {
		t.Errorf("expected bash PS4 to be injected; got: %v", got)
	}
}

func TestEnvWithPS4_StripsPreexistingPS4(t *testing.T) {
	t.Setenv("PS4", "STALE")
	got := buildEnv("NEW", false)
	count := 0
	for _, kv := range got {
		if strings.HasPrefix(kv, "PS4=") {
			count++
			if kv != "PS4=NEW" {
				t.Errorf("expected fresh PS4=NEW, got %q", kv)
			}
		}
	}
	if count != 1 {
		t.Errorf("expected exactly 1 PS4, got %d", count)
	}
}

func TestTracer_AttributesStartupFiles(t *testing.T) {
	for shell, rc := range startupFile {
		t.Run(shell, func(t *testing.T) {
			startupHome(t, shell, "\nexport FROM_RC=1\nfalse\n")
			trace, err := TracedStartupWith(shellTracer(t, shell))
			if err != nil {
				t.Fatalf("a failing last line is not an early exit: %v", err)
			}
			want := filepath.Join(os.Getenv("HOME"), rc)
			for _, e := range trace {
				if e.Name == "FROM_RC" {
					if e.File != want || e.Line != 2 {
						t.Errorf("got %s:%d, want %s:2", e.File, e.Line, want)
					}
					return
				}
			}
			t.Errorf("FROM_RC not traced; got %+v", trace)
		})
	}
}

func TestZshTracer_ErrorWhenZshUnavailable(t *testing.T) {
	t.Setenv("PATH", "")
	_, err := ZshTracer{}.RawTrace()
	if err == nil {
		t.Errorf("expected error when zsh cannot be found on $PATH")
	}
}

func TestCurrentEnv(t *testing.T) {
	t.Setenv("ENVOCABULARY_TEST", "two\nlines")
	got, err := CurrentEnv()
	if err != nil {
		t.Fatal(err)
	}
	if got["ENVOCABULARY_TEST"] != "two\nlines" {
		t.Errorf("got %q", got["ENVOCABULARY_TEST"])
	}
}

func TestCurrentEnv_ErrorWhenEnvBinaryMissing(t *testing.T) {
	t.Setenv("PATH", "")
	_, err := CurrentEnv()
	if err == nil {
		t.Errorf("expected error when `env` binary cannot be located")
	}
}

func TestTracer_TimeoutKeepsPartialTrace(t *testing.T) {
	setDuration(t, &traceTimeout, 3*time.Second)
	setDuration(t, &waitDelay, 200*time.Millisecond)
	for shell := range startupFile {
		t.Run(shell, func(t *testing.T) {
			startupHome(t, shell, "export EARLY=1\nsleep 20\n")
			trace, err := TracedStartupWith(shellTracer(t, shell))
			if err == nil || !strings.Contains(err.Error(), "timed out") {
				t.Errorf("want a timeout error, got %v", err)
			}
			if !slices.ContainsFunc(trace, func(e model.TraceEntry) bool { return e.Name == "EARLY" }) {
				t.Errorf("lines before the timeout must be kept; got %+v", trace)
			}
		})
	}
}

func TestTracer_DropsHalfWrittenLastLine(t *testing.T) {
	for shell := range startupFile {
		t.Run(shell, func(t *testing.T) {
			startupHome(t, shell, "export EARLY=1\nexec sh -c 'printf half-a-line >&2; exit 3'\n")
			out, err := shellTracer(t, shell).RawTrace()
			if err == nil {
				t.Error("want an incomplete-trace error")
			}
			if !strings.Contains(out, "EARLY") || !strings.HasSuffix(out, "\n") {
				t.Errorf("want whole lines only; got:\n%s", out)
			}
		})
	}
}

func TestBashTracer_ErrorWhenBashUnavailable(t *testing.T) {
	t.Setenv("PATH", "")
	_, err := BashTracer{}.RawTrace()
	if err == nil {
		t.Errorf("expected error when bash cannot be found on $PATH")
	}
}

func TestDetectShell(t *testing.T) {
	cases := map[string]string{
		"/bin/zsh":               "zsh",
		"/usr/local/bin/zsh":     "zsh",
		"/bin/bash":              "bash",
		"/opt/homebrew/bin/bash": "bash",
		"":                       "zsh",
		"/usr/bin/fish":          "zsh", // unsupported defaults to zsh
		"/bin/sh":                "zsh", // sh defaults to zsh too
	}
	for shellPath, want := range cases {
		t.Run(shellPath, func(t *testing.T) {
			t.Setenv("SHELL", shellPath)
			if got := DetectShell(); got != want {
				t.Errorf("DetectShell with SHELL=%q = %q, want %q", shellPath, got, want)
			}
		})
	}
}

func TestTracerForShell_ExplicitNames(t *testing.T) {
	z, err := TracerForShell("zsh")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := z.(ZshTracer); !ok {
		t.Errorf("zsh: got %T, want ZshTracer", z)
	}

	b, err := TracerForShell("bash")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.(BashTracer); !ok {
		t.Errorf("bash: got %T, want BashTracer", b)
	}
}

func TestTracerForShell_AutoDetect(t *testing.T) {
	t.Setenv("SHELL", "/bin/bash")
	got, err := TracerForShell("")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got.(BashTracer); !ok {
		t.Errorf("auto-detect with bash $SHELL: got %T, want BashTracer", got)
	}

	t.Setenv("SHELL", "/bin/zsh")
	got, err = TracerForShell("")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got.(ZshTracer); !ok {
		t.Errorf("auto-detect with zsh $SHELL: got %T, want ZshTracer", got)
	}
}

func TestTracerForShell_UnknownErrors(t *testing.T) {
	if _, err := TracerForShell("fish"); err == nil {
		t.Errorf("expected error for unsupported shell")
	}
	if _, err := TracerForShell("powershell"); err == nil {
		t.Errorf("expected error for unsupported shell")
	}
}

func TestTracedStartupWith_TypeIntegrity(t *testing.T) {
	raw := "+/x:1> > export FOO=bar"
	got, err := TracedStartupWith(fakeTracer{output: raw})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d entries, want 1", len(got))
	}
	want := model.TraceEntry{File: "/x", Line: 1, Name: "FOO", Raw: "export FOO=bar"}
	if !reflect.DeepEqual(got[0], want) {
		t.Errorf("got %+v, want %+v", got[0], want)
	}
}

func TestBuildEnv_BaselineResetsDeferredListVars(t *testing.T) {
	t.Setenv("PATH", "/opt/homebrew/bin:/usr/bin")
	t.Setenv("MANPATH", "/opt/man")
	t.Setenv("FPATH", "/opt/fpath")
	t.Setenv("EDITOR", "vim")

	got := buildEnv("PS", true)
	seen := map[string]string{}
	for _, kv := range got {
		if name, val, ok := strings.Cut(kv, "="); ok {
			seen[name] = val
		}
	}
	if seen["PATH"] != BaselinePath {
		t.Errorf("PATH = %q, want baseline %q", seen["PATH"], BaselinePath)
	}
	for _, n := range []string{"MANPATH", "FPATH"} {
		if _, ok := seen[n]; ok {
			t.Errorf("%s must be unset so the login chain rebuilds it", n)
		}
	}
	if seen["EDITOR"] != "vim" {
		t.Errorf("non-list vars must pass through; EDITOR = %q", seen["EDITOR"])
	}
}

func TestBuildEnv_NoBaselineKeepsInheritedLists(t *testing.T) {
	t.Setenv("PATH", "/opt/homebrew/bin:/usr/bin")
	got := buildEnv("PS", false)
	for _, kv := range got {
		if kv == "PATH=/opt/homebrew/bin:/usr/bin" {
			return
		}
	}
	t.Error("without baseline the inherited PATH must pass through unchanged")
}

func TestTracerForShellBaseline(t *testing.T) {
	z, err := TracerForShellBaseline("zsh")
	if err != nil {
		t.Fatal(err)
	}
	zt, ok := z.(ZshTracer)
	if !ok {
		t.Fatalf("zsh: got %T, want ZshTracer", z)
	}
	if !zt.BaselineLists {
		t.Error("baseline factory must set BaselineLists on the zsh tracer")
	}

	b, err := TracerForShellBaseline("bash")
	if err != nil {
		t.Fatal(err)
	}
	bt, ok := b.(BashTracer)
	if !ok {
		t.Fatalf("bash: got %T, want BashTracer", b)
	}
	if !bt.BaselineLists {
		t.Error("baseline factory must set BaselineLists on the bash tracer")
	}

	if _, err := TracerForShellBaseline("fish"); err == nil {
		t.Error("expected error for unsupported shell")
	}
}

func TestBaselineListValue(t *testing.T) {
	if got := BaselineListValue("PATH"); got != BaselinePath {
		t.Errorf("PATH: got %q, want %q", got, BaselinePath)
	}
	for _, n := range []string{"MANPATH", "INFOPATH", "EDITOR"} {
		if got := BaselineListValue(n); got != "" {
			t.Errorf("%s: got %q, want empty (the login chain rebuilds it)", n, got)
		}
	}
	orig := zshDefaultFpath
	t.Cleanup(func() { zshDefaultFpath = orig })
	zshDefaultFpath = func() string { return "/usr/share/zsh/functions" }
	if got := BaselineListValue("FPATH"); got != "/usr/share/zsh/functions" {
		t.Errorf("FPATH starts from zsh's built-in fpath; got %q", got)
	}
}

func TestZshDefaultFpath(t *testing.T) {
	needShell(t, "zsh")
	if got := zshDefaultFpath(); !strings.Contains(got, "/") {
		t.Errorf("zsh default fpath = %q", got)
	}
	t.Setenv("PATH", t.TempDir())
	if got := zshDefaultFpath(); got != "" {
		t.Errorf("without zsh the seed is empty; got %q", got)
	}
}

func TestSourceTargets(t *testing.T) {
	cases := []struct {
		target string
		file   string
		want   bool
	}{
		{"/u/helpers.zsh", "/u/helpers.zsh", true},
		{"~/helpers.zsh", "/Users/x/helpers.zsh", true},
		{`"$ZDOTDIR/helpers.zsh"`, "/u/helpers.zsh", true},
		{"/u/empty.zsh", "/u/.zprofile", false},
		{"", "/u/.zprofile", false},
		{`""`, "/u/.zprofile", false},
	}
	for _, tc := range cases {
		if got := sourceTargets(tc.target, tc.file); got != tc.want {
			t.Errorf("sourceTargets(%q, %q) = %v, want %v", tc.target, tc.file, got, tc.want)
		}
	}
}

func TestZshTracer_FunctionAndEvalLinesAreFileRelative(t *testing.T) {
	needShell(t, "zsh")
	dir := t.TempDir()
	rc := "# header\nsetvar() {\n  export FN_LINE_VAR=1\n}\nsetvar\neval 'export EVAL_LINE_A=1\nexport EVAL_LINE_B=2'\n"
	if err := os.WriteFile(filepath.Join(dir, ".zshrc"), []byte(rc), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZDOTDIR", dir)
	t.Setenv("HOME", dir)

	out, err := ZshTracer{}.RawTrace()
	if err != nil {
		t.Fatalf("RawTrace: %v", err)
	}
	want := map[string]int{"FN_LINE_VAR": 3, "EVAL_LINE_A": 6, "EVAL_LINE_B": 6}
	for _, e := range parseTrace(out) {
		if w, ok := want[e.Name]; ok {
			if e.Line != w {
				t.Errorf("%s traced at line %d, want %d", e.Name, e.Line, w)
			}
			delete(want, e.Name)
		}
	}
	if len(want) != 0 {
		t.Fatalf("not found in trace: %v\n%s", want, out)
	}
}

func TestTracedStartupWith_KeepsPartialTraceWithError(t *testing.T) {
	raw := "+/u/.zshrc:1> > export EARLY=1\n"
	got, err := TracedStartupWith(fakeTracer{output: raw, err: errors.New("zsh trace incomplete")})
	if err == nil {
		t.Fatal("expected the tracer error to be returned alongside the partial trace")
	}
	if len(got) != 1 || got[0].Name != "EARLY" {
		t.Errorf("partial trace must still be parsed; got %+v", got)
	}
}

func TestZshTracer_EarlyExitReportsIncompleteTrace(t *testing.T) {
	needShell(t, "zsh")
	dir := t.TempDir()
	rc := "export BEFORE_EXIT=1\nexit 3\nexport AFTER_EXIT=1\n"
	if err := os.WriteFile(filepath.Join(dir, ".zshrc"), []byte(rc), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZDOTDIR", dir)
	t.Setenv("HOME", dir)

	out, err := ZshTracer{}.RawTrace()
	if err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("want incomplete-trace error, got %v", err)
	}
	if !strings.Contains(out, "BEFORE_EXIT") {
		t.Errorf("partial output must be returned; got:\n%s", out)
	}
}

func TestTracer_BackgroundChildDoesNotHoldTheTrace(t *testing.T) {
	setDuration(t, &waitDelay, 500*time.Millisecond)
	for shell := range startupFile {
		t.Run(shell, func(t *testing.T) {
			startupHome(t, shell, "export WITH_DAEMON=1\n(sleep 20 &)\n")
			start := time.Now()
			out, err := shellTracer(t, shell).RawTrace()
			if err != nil {
				t.Fatalf("a backgrounded descendant holding stderr is not an incomplete trace; got %v", err)
			}
			if took := time.Since(start); took > 15*time.Second {
				t.Errorf("waited %s for the background child", took)
			}
			if !strings.Contains(out, "WITH_DAEMON") {
				t.Errorf("trace missing; got:\n%s", out)
			}
		})
	}
}

func buildEnvNoBaseline(ps4 string) []string { return buildEnv(ps4, false) }

func TestShellWarning(t *testing.T) {
	cases := map[string]bool{"/bin/zsh": false, "/bin/bash": false, "": false, "/opt/homebrew/bin/fish": true, "/bin/sh": true}
	for shell, want := range cases {
		t.Setenv("SHELL", shell)
		if got := ShellWarning() != ""; got != want {
			t.Errorf("SHELL=%q: warning=%v, want %v", shell, got, want)
		}
	}
}

func TestCommandKinds(t *testing.T) {
	if got, err := CommandKinds("zsh", []string{"bad name", "$(x)"}); err != nil || len(got) != 0 {
		t.Errorf("unsafe names are never sent to the shell: %v %v", got, err)
	}
	for _, shell := range []string{"zsh", "bash"} {
		if !hasShell(t, shell) {
			continue
		}
		got, err := CommandKinds(shell, []string{"ls", "cd", "envocabulary-no-such-command"})
		if err != nil {
			t.Fatalf("%s: %v", shell, err)
		}
		if got["ls"] == "none" || got["ls"] == "" || got["cd"] == "none" || got["cd"] == "" {
			t.Errorf("%s: ls and cd exist; got %v", shell, got)
		}
		if k := got["envocabulary-no-such-command"]; k != "none" {
			t.Errorf("%s: missing command kind = %q", shell, k)
		}
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := CommandKinds("zsh", []string{"ls"}); err == nil {
		t.Error("expected an error when the shell cannot run")
	}
}

func TestBashTracer_LongHome(t *testing.T) {
	needShell(t, "bash")
	home := filepath.Join(t.TempDir(), strings.Repeat("long", 20))
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	for name, content := range map[string]string{
		".bash_profile": "export FROM_PROFILE=1\n. ~/.bashrc\n",
		".bashrc":       "\neval 'export FROM_RC=2'\n",
		".profile":      "export NOT_READ=1\n",
	} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	orig := geteuid
	t.Cleanup(func() { geteuid = orig })
	for _, uid := range []int{0, os.Geteuid()} {
		geteuid = func() int { return uid }
		trace, err := TracedStartupWith(BashTracer{})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, e := range trace {
			got[e.Name] = fmt.Sprintf("%s:%d %d", strings.TrimPrefix(e.File, home), e.Line, len(e.Chain))
		}
		if got["FROM_PROFILE"] != "/.bash_profile:1 0" || got["FROM_RC"] != "/.bashrc:2 1" || got["NOT_READ"] != "" {
			t.Errorf("uid %d: got %v", uid, got)
		}
	}
}
