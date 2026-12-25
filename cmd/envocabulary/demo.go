package main

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/sreckoskocilic/envocabulary/internal/capture"
)

//go:embed all:showroom
var showroom embed.FS

var runDemoShell = func(home, self string, args []string, stdout, stderr io.Writer) error {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		return fmt.Errorf("the demo needs zsh: %w", err)
	}
	quoted := make([]string, 0, len(args)+2)
	for _, a := range append([]string{self, "report"}, args...) {
		quoted = append(quoted, "'"+strings.ReplaceAll(a, "'", `'\''`)+"'")
	}
	cmd := exec.Command(zsh, "-l", "-i", "-c", strings.Join(quoted, " "))
	cmd.Env = []string{
		"HOME=" + home,
		"PATH=" + capture.BaselinePath,
		"TERM=" + os.Getenv("TERM"),
		"COLUMNS=" + os.Getenv("COLUMNS"),
		"USER=" + os.Getenv("USER"),
		noUpdateCheckEnv + "=1",
	}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return cmd.Run()
}

func extractShowroom(dir string) error {
	return fs.WalkDir(showroom, "showroom", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dir, strings.TrimPrefix(path, "showroom"))
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		data, err := showroom.ReadFile(path)
		if err != nil {
			return err
		}
		mode := os.FileMode(0o600)
		if filepath.Base(filepath.Dir(path)) == "bin" {
			mode = 0o700
		}
		return os.WriteFile(target, data, mode)
	})
}

func runDemo(args []string, stdout, stderr io.Writer) int {
	self, err := os.Executable()
	if err != nil {
		return die(stderr, err)
	}
	home, err := os.MkdirTemp("", "envocabulary-demo-")
	if err != nil {
		return die(stderr, err)
	}
	defer os.RemoveAll(home)
	if err := extractShowroom(home); err != nil {
		return die(stderr, err)
	}
	if err := runDemoShell(home, self, args, stdout, stderr); err != nil {
		return die(stderr, err)
	}
	return 0
}
