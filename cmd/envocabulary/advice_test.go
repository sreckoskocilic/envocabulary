package main

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/sreckoskocilic/envocabulary/internal/capture"
	"github.com/sreckoskocilic/envocabulary/internal/report"
)

const dumpMark = "@@state@@"

var (
	dumpScripts = map[string]string{
		"zsh":  "echo " + dumpMark + "; typeset -p; alias -L; functions; setopt",
		"bash": "echo " + dumpMark + "; declare -p; export -p; alias; declare -f; shopt; set +o",
	}
	shellModes    = [][]string{{"-l", "-i", "-c"}, {"-i", "-c"}, {"-l", "-c"}, {"-c"}}
	volatileRe    = regexp.MustCompile(`^(?:(?:typeset|declare|export)\b[^=]*\b)?(?:_|RANDOM|SRANDOM|SECONDS|EPOCH\w*|PPID|TTY\w*|TTYIDLE|LINENO|BASHPID|BASH_\w+|PIPESTATUS|pipestatus|HISTCMD|epochtime|jobstates|jobtexts|SHLVL)(?:=|$)`)
	printedPathRe = regexp.MustCompile(`(?m)^.*/usr/bin[: ]/bin.*$`)
	pathVarRe     = regexp.MustCompile(`^(?:(?:typeset|declare|export)\b[^=]*\b)?(?:PATH|path)=`)
)

func childEnv(shell, home string) []string {
	return []string{"HOME=" + home, "PATH=" + capture.BaselinePath, "TERM=dumb", "SHELL=/bin/" + shell, "USER=u"}
}

func runShell(t *testing.T, shell, home string, mode []string, script string) string {
	t.Helper()
	cmd := exec.Command(shell, append(slices.Clone(mode), script)...)
	cmd.Env = childEnv(shell, home)
	cmd.Dir = home
	out, _ := cmd.Output()
	return string(out)
}

func shellState(t *testing.T, shell, home string, pathAdvice bool) []string {
	t.Helper()
	states := make([]string, len(shellModes))
	var wg sync.WaitGroup
	for i, mode := range shellModes {
		wg.Go(func() {
			before, after, _ := strings.Cut(runShell(t, shell, home, mode, dumpScripts[shell]), dumpMark)
			var kept []string
			for line := range strings.SplitSeq(after, "\n") {
				if volatileRe.MatchString(line) || pathAdvice && pathVarRe.MatchString(line) {
					continue
				}
				kept = append(kept, line)
			}
			states[i] = before + strings.Join(kept, "\n")
			if pathAdvice {
				states[i] = printedPathRe.ReplaceAllString(states[i], "")
				states[i] += "\nPATH " + usablePath(runShell(t, shell, home, mode, `printf '\n%s' "$PATH"`))
			}
		})
	}
	wg.Wait()
	return states
}

func usablePath(out string) string {
	var dirs []string
	for _, d := range strings.Split(out[strings.LastIndexByte(out, '\n')+1:], ":") {
		if _, err := os.Stat(d); err == nil && !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	return strings.Join(dirs, ":")
}

func applyAdvice(t *testing.T, home string, config map[string]string, advice []report.Finding) {
	t.Helper()
	for name, content := range config {
		lines := strings.Split(content, "\n")
		var out []string
		for i, line := range lines {
			at := "~/" + name + ":" + strconv.Itoa(i+1)
			k := slices.IndexFunc(advice, func(f report.Finding) bool { return f.Where == at })
			switch {
			case k < 0:
				out = append(out, line)
			case advice[k].Action == "replace":
				out = append(out, advice[k].Replace)
			}
		}
		if err := os.WriteFile(filepath.Join(home, name), []byte(strings.Join(out, "\n")), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func checkAdvice(t *testing.T, shell, home string, config map[string]string) map[string]int {
	t.Helper()
	applyAdvice(t, home, config, nil)
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/"+shell)
	t.Setenv("PATH", capture.BaselinePath)
	env := map[string]string{"HOME": home}
	for kv := range strings.SplitSeq(runShell(t, shell, home, shellModes[0], "env -0"), "\x00") {
		if name, value, ok := strings.Cut(kv, "="); ok {
			env[name[strings.LastIndexByte(name, '\n')+1:]] = value
		}
	}
	stubCurrentEnv(t, env, nil)
	r, err := buildReport(io.Discard, false, false)
	if err != nil {
		t.Fatal(err)
	}

	var advice []report.Finding
	count := map[string]int{}
	pathAdvice := map[string]bool{}
	for _, f := range r.Paths {
		pathAdvice[f.Where] = true
	}
	for _, f := range slices.Concat(r.NoEffect, r.Paths, r.Multiple, r.Missing) {
		count[f.Action]++
		if f.Action != "check" {
			advice = append(advice, f)
		}
	}
	if len(advice) == 0 {
		return count
	}
	plain, usable := shellState(t, shell, home, false), shellState(t, shell, home, true)
	try := func(applied []report.Finding) {
		want, onPath := plain, slices.ContainsFunc(applied, func(f report.Finding) bool { return pathAdvice[f.Where] })
		if onPath {
			want = usable
		}
		applyAdvice(t, home, config, applied)
		for i, got := range shellState(t, shell, home, onPath) {
			if got != want[i] {
				t.Errorf("%s %v: advice changes the environment\nadvice: %+v\nconfig: %s\n%s", shell, shellModes[i], applied, showConfig(config), firstDifference(want[i], got))
				return
			}
		}
	}
	for _, f := range advice {
		try([]report.Finding{f})
	}
	if len(advice) > 1 {
		try(advice)
	}
	return count
}

func firstDifference(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := range min(len(w), len(g)) {
		if w[i] != g[i] {
			return fmt.Sprintf("before: %s\nafter:  %s", w[i], g[i])
		}
	}
	return fmt.Sprintf("%d lines before, %d after", len(w), len(g))
}

func showConfig(config map[string]string) string {
	var b bytes.Buffer
	for _, name := range slices.Sorted(maps.Keys(config)) {
		fmt.Fprintf(&b, "\n--- %s\n%s", name, config[name])
	}
	return b.String()
}

func adviceHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	if err := os.CopyFS(home, os.DirFS("testdata/home")); err != nil {
		t.Fatal(err)
	}
	tools, err := filepath.Glob(filepath.Join(home, "bin", "*"))
	if err != nil || len(tools) == 0 {
		t.Fatalf("no tools in the test home: %v", err)
	}
	for _, tool := range tools {
		if err := os.Chmod(tool, 0o700); err != nil { //nolint:gosec // the stand-in tools must run
			t.Fatal(err)
		}
	}
	return home
}

func needShell(t *testing.T, shell string) {
	t.Helper()
	if _, err := exec.LookPath(shell); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("CI must have %s", shell)
		}
		t.Skip(shell + " not installed")
	}
	orig := tracedStartup
	t.Cleanup(func() { tracedStartup = orig })
	tracedStartup = capture.TracedStartupWith
	t.Setenv("ZDOTDIR", "")
	os.Unsetenv("ZDOTDIR")
}

func TestAdvice_TypicalConfigs(t *testing.T) {
	want := map[string]map[string]int{
		"bash-linux":   {"delete": 3, "replace": 2},
		"bash-macos":   {"delete": 1, "replace": 1},
		"zsh-omz":      {"delete": 2, "replace": 1},
		"zsh-tools":    {"delete": 2},
		"zsh-tangled":  {},
		"bash-tangled": {},
		"zsh-path":     {"check": 4},
		"bash-path":    {"check": 4},
	}
	dirs, err := os.ReadDir("testdata/configs")
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) != len(want) {
		t.Errorf("%d configs, %d expectations", len(dirs), len(want))
	}
	for _, d := range dirs {
		t.Run(d.Name(), func(t *testing.T) {
			shell, _, _ := strings.Cut(d.Name(), "-")
			needShell(t, shell)
			dir := filepath.Join("testdata", "configs", d.Name())
			files, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			config := map[string]string{}
			for _, f := range files {
				data, err := os.ReadFile(filepath.Join(dir, f.Name()))
				if err != nil {
					t.Fatal(err)
				}
				config[f.Name()] = string(data)
			}
			got := checkAdvice(t, shell, adviceHome(t), config)
			for _, action := range []string{"delete", "replace", "check"} {
				if action == "check" && !strings.HasSuffix(d.Name(), "-path") {
					continue
				}
				if got[action] != want[d.Name()][action] {
					t.Errorf("%d × %s, want %d", got[action], action, want[d.Name()][action])
				}
			}
		})
	}
}

var (
	commonLines = []string{
		"export A=1", "export A=2", "A=1", "A=2", "export A=1 B=2", "A=1 B=2", "export B=3", "B=$A", `export B="$A"`, "export B='$A'",
		"export A=$B", "C=$A", `export C="${A:-x}/$B"`, "export A=1 # note", "export A=1; echo one", "A=1 printenv A", "B=1 printenv A B",
		"echo $A", "unset A", "unset B", "[ -n \"$A\" ] && export B=9", "if [ -d /usr ]; then", "  export A=5", "fi",
		"alias x=ls", "alias x='ls -l'", "alias y=x", "alias x=ls y=pwd", "f() {", "  A=7", "}", "f",
		`eval "$(~/bin/fnm env)"`, "export FNM_DIR=/tmp", "export FNM_DIR=/usr", `eval "$(~/bin/brew shellenv)"`, "export HOMEBREW_PREFIX=/x",
		"export HOME=$HOME", "IFS=:", "IFS=' '", "source ~/env.sh", "source ~/gone.sh", ". ~/gone.sh || export B=4", "D=/gone", "D=/usr", "source $D/gone.sh",
		`export PATH="$HOME/bin:$PATH"`, `export PATH="$PATH:$HOME/bin"`, "PATH=$PATH:/gone", `export PATH="/gone:$HOME/bin:$PATH"`, "PATH=/usr/bin:/bin:/gone",
		"export PATH=~/bin:$PATH", "brew --version", "# comment", "", "cat <<EOF", "export A=8", "EOF", `export M="one`, `two"`, "export A=\\", "3",
	}
	shellLines = map[string][]string{
		"zsh":  {"path=(~/bin $path)", "path+=(/gone)", "typeset -U path", "alias -g x=ls", "arr=(1 2)", "typeset -gx A=6", "setopt noglob"},
		"bash": {"arr=(1 2)", "declare -x A=6", "shopt -s extglob", "[ -z \"$PS1\" ] && return", "export -n A", "case $- in *i*) ;; *) return;; esac"},
	}
	shellFiles = map[string][]string{"zsh": {".zshenv", ".zprofile", ".zshrc"}, "bash": {".bash_profile", ".bashrc"}}
)

func TestPath_IgnoresTheInheritedPath(t *testing.T) {
	for shell, rc := range map[string]string{"zsh": ".zshrc", "bash": ".bash_profile"} {
		t.Run(shell, func(t *testing.T) {
			needShell(t, shell)
			home := t.TempDir()
			applyAdvice(t, home, map[string]string{rc: `case ":$PATH:" in *:/gone:*) ;; *) export PATH="/gone:$PATH" ;; esac`}, nil)
			t.Setenv("HOME", home)
			t.Setenv("SHELL", "/bin/"+shell)
			t.Setenv("PATH", "/gone:"+capture.BaselinePath)
			var stdout, stderr bytes.Buffer
			if code := run([]string{"path", "PATH"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), rc+":1") {
				t.Errorf("path must find the line although /gone is already inherited; code %d\n%s%s", code, stdout.String(), stderr.String())
			}
			r, err := buildReport(io.Discard, false, false)
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Paths) != 1 || r.Paths[0].Where != "~/"+rc+":1" {
				t.Errorf("report must find the line although /gone is already inherited; got %+v", r.Paths)
			}
		})
	}
}

func TestAdvice_RandomConfigs(t *testing.T) {
	runs := 25
	if n, err := strconv.Atoi(os.Getenv("ADVICE_RUNS")); err == nil {
		runs = n
	}
	seed, _ := strconv.ParseUint(os.Getenv("ADVICE_SEED"), 10, 64)
	for _, shell := range []string{"zsh", "bash"} {
		t.Run(shell, func(t *testing.T) {
			needShell(t, shell)
			t.Logf("ADVICE_RUNS=%d ADVICE_SEED=%d", runs, seed)
			rng := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // reproducible test input
			pool := slices.Concat(commonLines, shellLines[shell])
			home := adviceHome(t)
			total := map[string]int{}
			for range runs {
				config := map[string]string{}
				for _, name := range shellFiles[shell] {
					lines := make([]string, rng.IntN(12))
					for i := range lines {
						lines[i] = pool[rng.IntN(len(pool))]
					}
					config[name] = strings.Join(lines, "\n") + "\n"
				}
				if shell == "bash" {
					config[".bash_profile"] += ". ~/.bashrc\n"
				}
				for action, n := range checkAdvice(t, shell, home, config) {
					total[action] += n
				}
			}
			t.Logf("%d configs: %v", runs, total)
			if total["delete"] == 0 {
				t.Error("no delete advice was exercised")
			}
		})
	}
}
