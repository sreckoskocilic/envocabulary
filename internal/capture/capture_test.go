package capture

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/sreckoskocilic/envocabulary/internal/model"
)

func TestParseNullSeparated(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want map[string]string
	}{
		{"empty", []byte{}, map[string]string{}},
		{"single", []byte("FOO=bar\x00"), map[string]string{"FOO": "bar"}},
		{"multiple", []byte("A=1\x00B=2\x00"), map[string]string{"A": "1", "B": "2"}},
		{"entry without equals is skipped", []byte("A=1\x00JUNK\x00B=2\x00"), map[string]string{"A": "1", "B": "2"}},
		{"empty value", []byte("A=\x00"), map[string]string{"A": ""}},
		{"value contains equals sign", []byte("A=b=c\x00"), map[string]string{"A": "b=c"}},
		{"newline in value", []byte("A=line1\nline2\x00B=2\x00"), map[string]string{"A": "line1\nline2", "B": "2"}},
		{"no trailing null", []byte("A=1"), map[string]string{"A": "1"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseNullSeparated(tc.in)
			if len(got) != len(tc.want) {
				t.Fatalf("len: got %d want %d (got=%v)", len(got), len(tc.want), got)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Errorf("key %q: got %q want %q", k, got[k], v)
				}
			}
		})
	}
}

func TestParseTrace(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []model.TraceEntry
	}{
		{
			"export assignment",
			"+/u/foo/.zshrc:3> > export FOO=bar\n",
			[]model.TraceEntry{{File: "/u/foo/.zshrc", Line: 3, Name: "FOO", Raw: "export FOO=bar"}},
		},
		{
			"bare assignment",
			"+/u/foo/.zshrc:5> > FOO=bar\n",
			[]model.TraceEntry{{File: "/u/foo/.zshrc", Line: 5, Name: "FOO", Raw: "FOO=bar"}},
		},
		{
			"typeset with combined flags",
			"+/u/foo/.zshrc:8> > typeset -gx FOO=bar\n",
			[]model.TraceEntry{{File: "/u/foo/.zshrc", Line: 8, Name: "FOO", Raw: "typeset -gx FOO=bar"}},
		},
		{
			"typeset with separate flags",
			"+/u/foo/.zshrc:9> > typeset -g -x FOO=bar\n",
			[]model.TraceEntry{{File: "/u/foo/.zshrc", Line: 9, Name: "FOO", Raw: "typeset -g -x FOO=bar"}},
		},
		{
			"declare with no flags",
			"+/u/foo/.zshrc:10> > declare FOO=bar\n",
			[]model.TraceEntry{{File: "/u/foo/.zshrc", Line: 10, Name: "FOO", Raw: "declare FOO=bar"}},
		},
		{
			"local with flag",
			"+/u/foo/.zshrc:11> > local -r FOO=bar\n",
			nil,
		},
		{
			"all writers preserved in order",
			"+/u/foo/.zprofile:1> > FOO=first\n+/u/foo/.zshrc:20> > FOO=second\n",
			[]model.TraceEntry{
				{File: "/u/foo/.zprofile", Line: 1, Name: "FOO", Raw: "FOO=first"},
				{File: "/u/foo/.zshrc", Line: 20, Name: "FOO", Raw: "FOO=second"},
			},
		},
		{
			"nested context double plus",
			"++/u/foo/.zshrc:15> > FOO=bar\n",
			[]model.TraceEntry{{File: "/u/foo/.zshrc", Line: 15, Name: "FOO", Raw: "FOO=bar"}},
		},
		{
			"deeply nested context",
			"++++/u/foo/helpers.zsh:4> > FOO=bar\n",
			[]model.TraceEntry{{File: "/u/foo/helpers.zsh", Line: 4, Name: "FOO", Raw: "FOO=bar"}},
		},
		{
			"non-assignment line ignored",
			"+/u/foo/.zshrc:30> > echo hello\n",
			nil,
		},
		{
			"value contains equals signs",
			"+/u/foo/.zshrc:31> > FOO=a=b=c\n",
			[]model.TraceEntry{{File: "/u/foo/.zshrc", Line: 31, Name: "FOO", Raw: "FOO=a=b=c"}},
		},
		{
			"non-trace lines in stream are ignored",
			"noise line\n+/u/foo/.zshrc:40> > FOO=bar\nmore noise\n",
			[]model.TraceEntry{{File: "/u/foo/.zshrc", Line: 40, Name: "FOO", Raw: "FOO=bar"}},
		},
		{
			"multiple vars in one line captures only first (known limitation)",
			"+/u/foo/.zshrc:50> > export A=1 B=2\n",
			[]model.TraceEntry{{File: "/u/foo/.zshrc", Line: 50, Name: "A", Raw: "export A=1 B=2"}},
		},
		{
			"empty input",
			"",
			nil,
		},
		{
			"chain from sourced file",
			"+/u/.zshrc:5> > source helpers.sh\n++/u/helpers.sh:3> > export FOO=bar\n",
			[]model.TraceEntry{
				{File: "/u/helpers.sh", Line: 3, Name: "FOO", Raw: "export FOO=bar", Chain: []string{"/u/.zshrc"}},
			},
		},
		{
			"deep chain from doubly-sourced file",
			"+/u/.zshrc:1> > source a.sh\n++/u/a.sh:1> > source b.sh\n+++/u/b.sh:2> > export X=1\n",
			[]model.TraceEntry{
				{File: "/u/b.sh", Line: 2, Name: "X", Raw: "export X=1", Chain: []string{"/u/.zshrc", "/u/a.sh"}},
			},
		},
		{
			"chain resets for new top-level file",
			"+/u/.zprofile:1> > export A=1\n+/u/.zshrc:1> > source h.sh\n++/u/h.sh:1> > export B=2\n",
			[]model.TraceEntry{
				{File: "/u/.zprofile", Line: 1, Name: "A", Raw: "export A=1"},
				{File: "/u/h.sh", Line: 1, Name: "B", Raw: "export B=2", Chain: []string{"/u/.zshrc"}},
			},
		},
		{
			"chain from sourced file at same depth",
			"+/u/.zshrc:5> > . helpers.sh\n+/u/helpers.sh:3> > export FOO=bar\n",
			[]model.TraceEntry{
				{File: "/u/helpers.sh", Line: 3, Name: "FOO", Raw: "export FOO=bar", Chain: []string{"/u/.zshrc"}},
			},
		},
		{
			"no chain for top-level assignments",
			"+/u/.zshrc:1> > export A=1\n+/u/.zprofile:5> > export B=2\n",
			[]model.TraceEntry{
				{File: "/u/.zshrc", Line: 1, Name: "A", Raw: "export A=1"},
				{File: "/u/.zprofile", Line: 5, Name: "B", Raw: "export B=2"},
			},
		},
		{
			"chain pops correctly on return from source",
			"+/u/.zshrc:1> > source a.sh\n++/u/a.sh:1> > export X=1\n+/u/.zshrc:2> > export Y=2\n",
			[]model.TraceEntry{
				{File: "/u/a.sh", Line: 1, Name: "X", Raw: "export X=1", Chain: []string{"/u/.zshrc"}},
				{File: "/u/.zshrc", Line: 2, Name: "Y", Raw: "export Y=2"},
			},
		},
		{
			"circular source chain breaks on re-entry",
			"+/u/a.sh:1> > source b.sh\n+/u/b.sh:1> > source a.sh\n+/u/a.sh:2> > export X=1\n",
			[]model.TraceEntry{
				{File: "/u/a.sh", Line: 2, Name: "X", Raw: "export X=1"},
			},
		},
		{
			"function body keeps file-relative line and zsh context",
			"+/u/nvm.sh:3969> nvm> export NVM_BIN=/u/bin\n",
			[]model.TraceEntry{{File: "/u/nvm.sh", Line: 3969, Name: "NVM_BIN", Raw: "export NVM_BIN=/u/bin"}},
		},
		{
			"eval body attributed to the eval line",
			"+/u/.zprofile:6> /u/.zprofile> eval $'export A=1\\nexport B=2'\n+/u/.zprofile:7> (eval)> export A=1\n+/u/.zprofile:8> (eval)> export B=2\n+/u/.zprofile:9> /u/.zprofile> export C=3\n",
			[]model.TraceEntry{
				{File: "/u/.zprofile", Line: 6, Name: "A", Raw: "export A=1"},
				{File: "/u/.zprofile", Line: 6, Name: "B", Raw: "export B=2"},
				{File: "/u/.zprofile", Line: 9, Name: "C", Raw: "export C=3"},
			},
		},
		{
			"nested eval stays on the outer eval line",
			"+/u/.zshrc:4> /u/.zshrc> eval 'eval export A=1'\n+/u/.zshrc:5> (eval)> eval export A=1\n+/u/.zshrc:6> (eval)> export A=1\n",
			[]model.TraceEntry{{File: "/u/.zshrc", Line: 4, Name: "A", Raw: "export A=1"}},
		},
		{
			"eval context without a recorded eval keeps its line",
			"+/u/.zshrc:12> (eval)> export A=1\n",
			[]model.TraceEntry{{File: "/u/.zshrc", Line: 12, Name: "A", Raw: "export A=1"}},
		},
		{
			"eval line is tracked per file",
			"+/u/.zprofile:6> /u/.zprofile> eval x\n+/u/.zshrc:2> /u/.zshrc> eval y\n+/u/.zprofile:7> (eval)> export A=1\n",
			[]model.TraceEntry{{File: "/u/.zprofile", Line: 6, Name: "A", Raw: "export A=1"}},
		},
		{
			"source target stops at semicolon so chain still builds",
			"+/u/.zshrc:1> > source helpers.sh; echo hi\n++/u/helpers.sh:3> > export FOO=bar\n",
			[]model.TraceEntry{{File: "/u/helpers.sh", Line: 3, Name: "FOO", Raw: "export FOO=bar", Chain: []string{"/u/.zshrc"}}},
		},
		{
			"bash format with empty function context",
			"+/u/.bashrc:3> > export A=1\n+/u/.bashrc:1> setup> export B=2\n",
			[]model.TraceEntry{
				{File: "/u/.bashrc", Line: 3, Name: "A", Raw: "export A=1"},
				{File: "/u/.bashrc", Line: 1, Name: "B", Raw: "export B=2"},
			},
		},
		{
			"old two-field format is not parsed",
			"+/u/.zshrc:3> export A=1\n",
			nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseTrace(tc.in)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestParseTrace_EmptySourceDoesNotFabricateChain(t *testing.T) {
	in := "+/u/.zshenv:9> > source /u/empty.zsh\n" +
		"+/u/.zprofile:1> > export A=1\n"
	got := parseTrace(in)
	if len(got) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(got))
	}
	if len(got[0].Chain) != 0 {
		t.Errorf("the sourced file produced no trace lines, so .zprofile has no parent; got Chain=%v", got[0].Chain)
	}
}

func TestParseTrace_RealSourceStillBuildsChain(t *testing.T) {
	in := "+/u/.zshrc:9> > source /u/helpers.zsh\n" +
		"+/u/helpers.zsh:2> > export A=1\n"
	got := parseTrace(in)
	if len(got) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(got))
	}
	if len(got[0].Chain) != 1 || got[0].Chain[0] != "/u/.zshrc" {
		t.Errorf("expected Chain=[/u/.zshrc], got %v", got[0].Chain)
	}
}

func TestBoundedWriter(t *testing.T) {
	w := &boundedWriter{max: 10}
	n, err := w.Write([]byte("hello"))
	if err != nil || n != 5 {
		t.Fatalf("first write: n=%d err=%v", n, err)
	}
	n, err = w.Write([]byte("world"))
	if err != nil || n != 5 {
		t.Fatalf("second write: n=%d err=%v", n, err)
	}
	if w.String() != "helloworld" {
		t.Errorf("got %q", w.String())
	}
}

func TestBoundedWriter_Overflow(t *testing.T) {
	w := &boundedWriter{max: 10}
	w.Write([]byte("12345"))
	_, err := w.Write([]byte("678901"))
	if err == nil {
		t.Fatal("expected error on overflow")
	}
	if !strings.Contains(err.Error(), "100 MB") {
		t.Errorf("expected trace-too-large error; got %v", err)
	}
}

func TestParseTrace_SkipsAssignmentsThatDoNotSetTheEnv(t *testing.T) {
	trace := strings.Join([]string{
		"+/u/.zshrc:1> /u/.zshrc> export A=real",
		"+/u/.zshrc:2> /u/.zshrc> A=temp +/u/.zshrc:2> /u/.zshrc> true",
		"+/u/.zshrc:3> /u/.zshrc> A=temp ls /dev/null",
		"+/u/.zshrc:4> /u/.zshrc> A=1 B='x y' command true",
		"+/u/.zshrc:5> f> local A=inner",
		"+/u/.zshrc:5> f> typeset A=inner",
		"+/u/.zshrc:5> f> declare -x A=inner",
		"+/u/.zshrc:5> (anon)> typeset A=inner",
		"+/u/.zshrc:6> /u/.zshrc> L=+/u/.zshrc:6> /u/.zshrc> echo x",
		"",
	}, "\n")
	got := parseTrace(trace)
	if len(got) != 1 || got[0].Line != 1 {
		t.Errorf("only the export on line 1 sets A; got %+v", got)
	}
}

func TestParseTrace_KeepsRealAssignments(t *testing.T) {
	trace := strings.Join([]string{
		"+/u/.zshrc:1> /u/.zshrc> A=1 ",
		"+/u/.zshrc:2> /u/.zshrc> B=y C=z ",
		"+/u/.zshrc:3> /u/.zshrc> D=( a b 'c d' ) ",
		"+/u/.zshrc:4> /u/.zshrc> E='x +y:1> z' ",
		"+/u/.zshrc:5> /u/.zshrc> F=$'a\\' b' ",
		"+/u/.zshrc:6> /u/.zshrc> typeset G=1",
		"+/u/.zshrc:7> f> typeset -gx H=1",
		"+/u/.zshrc:7> f> I=1 ",
		"+/u/.zshrc:7> f> export J=1",
		"+/u/.zshrc:8> (eval)> typeset K=1",
		"+/u/.bashrc:9> > declare L=1",
		"+/u/.bashrc:10> source> declare M=1",
		"",
	}, "\n")
	got := parseTrace(trace)
	names := make([]string, 0, len(got))
	for _, e := range got {
		names = append(names, e.Name)
	}
	want := []string{"A", "B", "D", "E", "F", "G", "H", "I", "J", "K", "L", "M"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("got %v\nwant %v", names, want)
	}
}

func TestParseTrace_BashEvalBodyResolvesToEvalLine(t *testing.T) {
	raw := strings.Join([]string{
		"++/h/.bashrc:1> > export FOO=2",
		"+++/h/.bashrc:2> > cat /tmp/generated.sh",
		"++/h/.bashrc:2> > eval 'export FOO=1",
		"export BAR=3'",
		"+++/h/.bashrc:2> > export FOO=1",
		"+++/h/.bashrc:3> > export BAR=3",
		"++/h/.bashrc:3> > export BAR=4",
		"+++/h/.bashrc:5> > date",
		"++/h/.bashrc:5> > export D=x",
	}, "\n")
	entries := parseTrace(raw)
	got := make([]string, 0, len(entries))
	for _, e := range entries {
		got = append(got, fmt.Sprintf("%s:%d", e.Name, e.Line))
	}
	want := []string{"FOO:1", "FOO:2", "BAR:2", "BAR:3", "D:5"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("got %v, want %v", got, want)
	}
}
