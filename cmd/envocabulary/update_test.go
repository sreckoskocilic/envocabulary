package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func stubRelease(t *testing.T, tag string, delay time.Duration) *atomic.Int32 {
	t.Helper()
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
		}
		if tag != "" {
			w.Header().Set("Location", "/releases/tag/"+tag)
			w.WriteHeader(http.StatusFound)
		}
	}))
	t.Cleanup(srv.Close)
	origURL, origTerminal, origVersion := latestReleaseURL, isTerminal, version
	t.Cleanup(func() { latestReleaseURL, isTerminal, version = origURL, origTerminal, origVersion })
	latestReleaseURL, version = srv.URL, "1.3.0"
	isTerminal = func(io.Writer) bool { return true }
	t.Setenv(noUpdateCheckEnv, "")
	return &asked
}

func TestRunReport_UpdateNotice(t *testing.T) {
	for _, tc := range []struct {
		why, tag, have string
		want           bool
	}{
		{"newer release", "v1.10.0", "1.9.0", true},
		{"same release", "v1.3.0", "1.3.0", false},
		{"older release", "v1.2.9", "1.3.0", false},
		{"unreadable tag", "v1.4.0-\x1b[31m", "1.3.0", false},
		{"no release", "", "1.3.0", false},
	} {
		t.Run(tc.why, func(t *testing.T) {
			setupFakeShellHome(t, map[string]string{".zshrc": "export A=1\n"})
			stubRelease(t, tc.tag, 0)
			version = tc.have
			var stdout, stderr bytes.Buffer
			if code := runReport(nil, &stdout, &stderr); code != 0 {
				t.Fatalf("got %d: %s", code, stderr.String())
			}
			notice := "UPDATE AVAILABLE: 1.10.0  (you have 1.9.0)"
			if got := strings.Contains(stderr.String(), notice); got != tc.want || !tc.want && strings.Contains(stderr.String(), "UPDATE") {
				t.Errorf("stderr = %q", stderr.String())
			}
			if strings.Contains(stdout.String(), "UPDATE") {
				t.Error("the notice must not end up in saved output")
			}
		})
	}
}

func TestRunReport_UpdateNoticeWithHTML(t *testing.T) {
	setupFakeShellHome(t, map[string]string{".zshrc": "export A=1\n"})
	stubRelease(t, "v1.4.0", 0)
	t.Chdir(t.TempDir())
	var stdout, stderr bytes.Buffer
	if code := runReport([]string{"--html"}, &stdout, &stderr); code != 0 || !strings.Contains(stderr.String(), "UPDATE AVAILABLE: 1.4.0") {
		t.Errorf("code %d, stderr %q", code, stderr.String())
	}
}

func TestReport_NoUpdateRequest(t *testing.T) {
	for why, tc := range map[string]struct {
		args  []string
		setup func(t *testing.T)
	}{
		"turned off":        {nil, func(t *testing.T) { t.Helper(); t.Setenv(noUpdateCheckEnv, "1") }},
		"not a terminal":    {nil, func(t *testing.T) { t.Helper(); isTerminal = func(io.Writer) bool { return false } }},
		"--static":          {[]string{"--static"}, func(*testing.T) {}},
		"built from source": {nil, func(*testing.T) { version = "1.3.1-0.20261225062208-5786c7a3e74b+dirty" }},
	} {
		t.Run(why, func(t *testing.T) {
			setupFakeShellHome(t, map[string]string{".zshrc": "export A=1\n"})
			asked := stubRelease(t, "v9.0.0", 0)
			tc.setup(t)
			var stdout, stderr bytes.Buffer
			if code := runReport(tc.args, &stdout, &stderr); code != 0 {
				t.Fatalf("got %d: %s", code, stderr.String())
			}
			if asked.Load() != 0 || strings.Contains(stderr.String(), "UPDATE") {
				t.Errorf("%d requests, stderr %q", asked.Load(), stderr.String())
			}
		})
	}
}

func TestUpdateCheck_SlowNetworkIsSilent(t *testing.T) {
	stubRelease(t, "v9.0.0", 20*time.Second)
	orig := updateTimeout
	t.Cleanup(func() { updateTimeout = orig })
	updateTimeout = 50 * time.Millisecond
	var stderr bytes.Buffer
	start := time.Now()
	startUpdateCheck("1.3.0", &stderr)()
	if took := time.Since(start); took > 10*time.Second || stderr.Len() != 0 {
		t.Errorf("took %s, stderr %q", took, stderr.String())
	}
}

func TestIsTerminal_BufferIsNot(t *testing.T) {
	if isTerminal(&bytes.Buffer{}) {
		t.Error("a buffer is not a terminal")
	}
}
