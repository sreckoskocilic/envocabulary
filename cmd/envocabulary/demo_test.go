package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func stubDemoShell(t *testing.T, err error) (gotHome *string, gotArgs *[]string) {
	t.Helper()
	orig := runDemoShell
	t.Cleanup(func() { runDemoShell = orig })
	var home string
	var args []string
	runDemoShell = func(h, _ string, a []string, stdout, _ io.Writer) error {
		home, args = h, a
		if _, statErr := os.Stat(filepath.Join(h, ".zshrc")); statErr != nil {
			t.Errorf("demo .zshrc not unpacked: %v", statErr)
		}
		info, statErr := os.Stat(filepath.Join(h, "bin", "demo"))
		if statErr != nil || info.Mode().Perm()&0o100 == 0 {
			t.Errorf("bin/demo must be executable: %v %v", info, statErr)
		}
		_, _ = io.WriteString(stdout, "demo ran\n")
		return err
	}
	return &home, &args
}

func TestRunReport_Demo(t *testing.T) {
	home, args := stubDemoShell(t, nil)
	var stdout, stderr bytes.Buffer
	if code := runReport([]string{"--demo", "--html", "--static"}, &stdout, &stderr); code != 0 {
		t.Fatalf("got %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "demo ran") {
		t.Errorf("stdout = %q", stdout.String())
	}
	if strings.Join(*args, " ") != "--html --static" {
		t.Errorf("flags passed = %v", *args)
	}
	if _, err := os.Stat(*home); !os.IsNotExist(err) {
		t.Errorf("demo home %s should be removed, stat err %v", *home, err)
	}
}

func TestRunReport_DemoShellFails(t *testing.T) {
	stubDemoShell(t, errors.New("the demo needs zsh"))
	var stdout, stderr bytes.Buffer
	if code := runReport([]string{"--demo"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "needs zsh") {
		t.Errorf("code %d, stderr %q", code, stderr.String())
	}
}

func TestRunDemoShell_NoZsh(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if err := runDemoShell(t.TempDir(), "/bin/true", nil, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "needs zsh") {
		t.Errorf("err = %v", err)
	}
}
