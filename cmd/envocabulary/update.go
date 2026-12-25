package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sreckoskocilic/envocabulary/internal/report"
)

const (
	noUpdateCheckEnv = "ENVOCABULARY_NO_UPDATE_CHECK"
	updateNotice     = `
%[1]s━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
  UPDATE AVAILABLE: %[3]s  (you have %[4]s)
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━%[2]s
  Always use the latest version. Update with:

  curl -fsSL https://raw.githubusercontent.com/sreckoskocilic/envocabulary/main/install.sh | sh

`
)

var (
	latestReleaseURL = "https://github.com/sreckoskocilic/envocabulary/releases/latest"
	updateTimeout    = time.Second
	isTerminal       = func(w io.Writer) bool {
		f, ok := w.(*os.File)
		return ok && report.IsTerminal(f)
	}
)

func startUpdateCheck(current string, stderr io.Writer) (printNotice func()) {
	have, ok := parseVersion(current)
	if !ok || os.Getenv(noUpdateCheckEnv) != "" || !isTerminal(stderr) {
		return func() {}
	}
	found := make(chan string, 1)
	go func() { found <- latestRelease() }()
	return func() {
		latest := <-found
		if v, ok := parseVersion(latest); ok && slices.Compare(v, have) > 0 {
			bold, reset := "\x1b[1;33m", "\x1b[0m"
			if os.Getenv("NO_COLOR") != "" {
				bold, reset = "", ""
			}
			fmt.Fprintf(stderr, updateNotice, bold, reset, latest, current)
		}
	}
}

// The redirect of the releases page names the latest tag without the API's rate limit.
func latestRelease() string {
	client := http.Client{
		Timeout:       updateTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Head(latestReleaseURL)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	return strings.TrimPrefix(path.Base(resp.Header.Get("Location")), "v")
}

func parseVersion(s string) ([]int, bool) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return nil, false
	}
	v := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 31)
		if err != nil {
			return nil, false
		}
		v[i] = int(n)
	}
	return v, true
}
