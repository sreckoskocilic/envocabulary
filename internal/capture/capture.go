package capture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sreckoskocilic/envocabulary/internal/model"
)

const maxTraceBytes = 100 * 1024 * 1024

var (
	traceTimeout = 30 * time.Second
	waitDelay    = 5 * time.Second
)

var errTraceTooLarge = errors.New("trace output exceeded 100 MB; shell startup may contain a loop")

type boundedWriter struct {
	buf bytes.Buffer
	max int
}

func (w *boundedWriter) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.max {
		return 0, errTraceTooLarge
	}
	return w.buf.Write(p)
}

func (w *boundedWriter) String() string { return w.buf.String() }

var CurrentEnv = currentEnv

func currentEnv() (map[string]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), traceTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "env", "-0").Output()
	if err != nil {
		return nil, fmt.Errorf("env -0: %w", err)
	}
	return parseNullSeparated(out), nil
}

type ZshTracer struct{ BaselineLists bool }

func (t ZshTracer) RawTrace() (string, error) {
	return runTrace("zsh", "+%x:%I> %N> ", t.BaselineLists)
}

type BashTracer struct{ BaselineLists bool }

func (t BashTracer) RawTrace() (string, error) {
	out, err := runTrace("bash", `+${BASH_SOURCE/#$HOME/@}:${LINENO}> ${FUNCNAME:-}> `, t.BaselineLists)
	return homeMarkRe.ReplaceAllString(out, "${1}"+strings.ReplaceAll(os.Getenv("HOME"), "$", "$$")+"/"), err
}

// Bash 3.2 cuts an expanded PS4 at 99 bytes, so the home directory is traced as "@".
var homeMarkRe = regexp.MustCompile(`(?m)^(\++)@/`)

func runTrace(shell, ps4 string, baselineLists bool) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), traceTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, traceArgs(shell, ps4)...) //nolint:gosec // fixed shells and scripts
	cmd.Env = buildEnv(ps4, baselineLists)
	stderr := &boundedWriter{max: maxTraceBytes}
	cmd.Stderr = stderr
	cmd.WaitDelay = waitDelay
	err := cmd.Run()
	out := stderr.String()
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		return out, nil
	}
	if ctx.Err() != nil {
		err = fmt.Errorf("timed out after %s", traceTimeout)
	}
	if out == "" {
		return "", fmt.Errorf("%s trace unavailable: %w", shell, err)
	}
	if i := strings.LastIndexByte(out, '\n'); i >= 0 {
		out = out[:i+1]
	}
	return out, fmt.Errorf("%s trace incomplete, shell exited early: %w", shell, err)
}

var geteuid = os.Geteuid

const bashLoginFiles = `[ -r /etc/profile ] && . /etc/profile
for f in ~/.bash_profile ~/.bash_login ~/.profile; do [ -r "$f" ] && { . "$f"; break; }; done
exit 0`

// Bash 4.4+ ignores PS4 from the environment when run as root, so it is set before the startup files.
func traceArgs(shell, ps4 string) []string {
	if shell == "bash" && geteuid() == 0 {
		return []string{"--noprofile", "-l", "-i", "-c", "PS4='" + ps4 + "'; set -x\n" + bashLoginFiles}
	}
	return []string{"-l", "-i", "-x", "-c", "exit 0"}
}

type Tracer interface {
	RawTrace() (string, error)
}

func TracedStartupWith(t Tracer) ([]model.TraceEntry, error) {
	raw, err := t.RawTrace()
	if raw == "" {
		return nil, err
	}
	return parseTrace(raw), err
}

func DetectShell() string {
	if filepath.Base(os.Getenv("SHELL")) == "bash" {
		return "bash"
	}
	return "zsh"
}

func ShellWarning() string {
	base := filepath.Base(os.Getenv("SHELL"))
	switch base {
	case "zsh", "bash", ".":
		return ""
	}
	return fmt.Sprintf("$SHELL is %s; tracing zsh instead, pass --shell zsh|bash to choose", base)
}

func TracerForShell(name string) (Tracer, error) { return tracerFor(name, false) }

func TracerForShellBaseline(name string) (Tracer, error) { return tracerFor(name, true) }

func tracerFor(name string, baselineLists bool) (Tracer, error) {
	if name == "" {
		name = DetectShell()
	}
	switch name {
	case "zsh":
		return ZshTracer{BaselineLists: baselineLists}, nil
	case "bash":
		return BashTracer{BaselineLists: baselineLists}, nil
	}
	return nil, fmt.Errorf("unsupported shell %q (want zsh or bash)", name)
}

const BaselinePath = "/usr/bin:/bin:/usr/sbin:/sbin"

func BaselineListValue(name string) string {
	switch name {
	case "PATH":
		return BaselinePath
	case "FPATH":
		return zshDefaultFpath()
	}
	return ""
}

var zshDefaultFpath = func() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "zsh", "-f", "-c", "print -rn -- ${(j.:.)fpath}")
	cmd.Env = []string{"PATH=" + BaselinePath}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func buildEnv(ps4 string, baselineLists bool) []string {
	e := os.Environ()
	out := make([]string, 0, len(e)+2)
	for _, kv := range e {
		if strings.HasPrefix(kv, "PS4=") {
			continue
		}
		if baselineLists {
			if name, _, ok := strings.Cut(kv, "="); ok && model.IsDeferredListVar(name) {
				continue
			}
		}
		out = append(out, kv)
	}
	if baselineLists {
		out = append(out, "PATH="+BaselinePath)
	}
	out = append(out, "PS4="+ps4)
	return out
}

func parseNullSeparated(b []byte) map[string]string {
	m := make(map[string]string)
	for entry := range bytes.SplitSeq(b, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		before, after, ok := bytes.Cut(entry, []byte{'='})
		if !ok {
			continue
		}
		m[string(before)] = string(after)
	}
	return m
}

var (
	traceLineRe  = regexp.MustCompile(`^(\++)(.+?):(\d+)> ([^>]*)> (.*)$`)
	evalRe       = regexp.MustCompile(`^eval(?:\s|$)`)
	assignRe     = regexp.MustCompile(`(?:^|\s)(?:export\s+|typeset(?:\s+-[a-zA-Z]+)*\s+|declare(?:\s+-[a-zA-Z]+)*\s+|local(?:\s+-[a-zA-Z]+)*\s+)?([A-Za-z_][A-Za-z0-9_]*)=`)
	sourceRe     = regexp.MustCompile(`^(?:source|\.)\s+([^\s;&|]+)`)
	bareAssignRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\[[^]]*\])?\+?=`)
	declRe       = regexp.MustCompile(`^(local|typeset|declare)((?:\s+-[a-zA-Z]+)*)\s`)
)

func sourceTargets(target, file string) bool {
	t := strings.Trim(target, `"'`)
	if t == "" {
		return false
	}
	return filepath.Base(t) == filepath.Base(file)
}

func parseTrace(s string) []model.TraceEntry {
	lines := strings.Split(s, "\n")
	var entries []model.TraceEntry //nolint:prealloc // most lines are non-trace noise
	var stack []string
	currentFile := ""
	pendingSource := ""
	evals := evalLines{}
	var body evalBody

	for _, line := range lines {
		m := traceLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		file, lineStr, ctx, rest := m[2], m[3], m[4], m[5]
		ln, _ := strconv.Atoi(lineStr)
		ln = body.resolve(file, len(m[1]), ln)
		ln, isEval := evals.resolve(file, ctx, rest, ln)
		if isEval {
			body = evalBody{file: file, line: ln, depth: len(m[1]), active: true}
		}

		if file != currentFile {
			stack = enterFile(stack, pendingSource, file)
			currentFile = file
		}

		if sm := sourceRe.FindStringSubmatch(rest); sm != nil {
			pendingSource = sm[1]
		} else {
			pendingSource = ""
		}

		if isEval {
			continue
		}
		name, ok := writtenName(rest, ctx, file)
		if !ok {
			continue
		}
		entry := model.TraceEntry{File: file, Line: ln, Name: name, Raw: rest}
		if len(stack) > 1 {
			entry.Chain = make([]string, len(stack)-1)
			copy(entry.Chain, stack[:len(stack)-1])
		}
		entries = append(entries, entry)
	}
	return entries
}

// Bash has no (eval) marker: an eval body is traced one "+" deeper, with line numbers offset from the eval.
type evalBody struct {
	file   string
	line   int
	depth  int
	active bool
}

func (b *evalBody) resolve(file string, depth, ln int) int {
	if b.active && file == b.file && depth > b.depth {
		return b.line
	}
	b.active = false
	return ln
}

type evalLines map[string]int

func (e evalLines) resolve(file, ctx, rest string, ln int) (int, bool) {
	if ctx == "(eval)" {
		if l, ok := e[file]; ok {
			ln = l
		}
	}
	isEval := evalRe.MatchString(rest)
	if isEval {
		e[file] = ln
	}
	return ln, isEval
}

func enterFile(stack []string, pendingSource, file string) []string {
	if idx := fileIndex(stack, file); idx >= 0 {
		return stack[:idx+1]
	}
	if pendingSource != "" && sourceTargets(pendingSource, file) {
		return append(stack, file)
	}
	return []string{file}
}

func fileIndex(stack []string, file string) int {
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i] == file {
			return i
		}
	}
	return -1
}

func writtenName(rest, ctx, file string) (string, bool) {
	am := assignRe.FindStringSubmatch(rest)
	if am == nil || isLocalAssign(rest, ctx, file) || isCommandPrefix(rest) {
		return "", false
	}
	return am[1], true
}

func isLocalAssign(rest, ctx, file string) bool {
	m := declRe.FindStringSubmatch(rest)
	if m == nil {
		return false
	}
	if m[1] == "local" {
		return true
	}
	return inFunction(ctx, file) && !strings.Contains(m[2], "g")
}

func inFunction(ctx, file string) bool {
	switch ctx {
	case "", file, "(eval)", "source", "main":
		return false
	}
	return true
}

func isCommandPrefix(rest string) bool {
	s := rest
	for {
		m := bareAssignRe.FindString(s)
		if m == "" {
			return s != rest && strings.TrimSpace(s) != ""
		}
		s = strings.TrimLeft(skipValue(s[len(m):]), " ")
		if s == "" {
			return false
		}
	}
}

func skipValue(s string) string {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\':
			i++
		case c == '\'':
			i = closingQuote(s, i+1, '\'', false)
		case c == '$' && i+1 < len(s) && s[i+1] == '\'':
			i = closingQuote(s, i+2, '\'', true)
		case c == '"':
			i = closingQuote(s, i+1, '"', true)
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == ' ' && depth <= 0:
			return s[i:]
		}
	}
	return ""
}

func closingQuote(s string, i int, quote byte, escapes bool) int {
	for ; i < len(s); i++ {
		if escapes && s[i] == '\\' {
			i++
			continue
		}
		if s[i] == quote {
			return i
		}
	}
	return len(s)
}

var commandNameRe = regexp.MustCompile(`^[A-Za-z0-9_.+-]+$`)

var CommandKinds = commandKinds

func commandKinds(shell string, names []string) (map[string]string, error) {
	var safe []string
	for _, n := range names {
		if commandNameRe.MatchString(n) {
			safe = append(safe, n)
		}
	}
	if len(safe) == 0 {
		return map[string]string{}, nil
	}
	script := "whence -w -- " + strings.Join(safe, " ")
	if shell == "bash" {
		script = "for n in " + strings.Join(safe, " ") + `; do printf '%s: %s\n' "$n" "$(type -t -- "$n" || echo none)"; done`
	}
	ctx, cancel := context.WithTimeout(context.Background(), traceTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-l", "-i", "-c", script)
	cmd.WaitDelay = waitDelay
	out, err := cmd.Output()
	if len(out) == 0 && err != nil {
		return nil, fmt.Errorf("%s: checking alias commands: %w", shell, err)
	}
	wanted := map[string]bool{}
	for _, n := range safe {
		wanted[n] = true
	}
	kinds := map[string]string{}
	for line := range strings.SplitSeq(string(out), "\n") {
		name, kind, ok := strings.Cut(strings.TrimSpace(line), ": ")
		if ok && wanted[name] {
			kinds[name] = kind
		}
	}
	return kinds, nil
}
