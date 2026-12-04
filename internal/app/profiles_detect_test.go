package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestClassifyRunError(t *testing.T) {
	cases := map[string]string{
		"Not logged in · Please run /login":                                             "not_logged_in",
		"API Error: 401 {\"type\":\"authentication_error\"}":                            "not_logged_in",
		"OAuth token has expired. Please obtain a new token":                            "not_logged_in",
		"Claude AI usage limit reached|1796500000":                                      "usage_limit",
		"You've hit your limit · resets 5pm (Asia/Tehran)":                              "usage_limit",
		"API Error: 429 {\"type\":\"error\",\"error\":{\"type\":\"rate_limit_error\"}}": "usage_limit",
		"Error: ENOENT: no such file":                                                   "",
		"":                                                                              "",
		"Status 1401 done":                                                              "",
	}
	for in, want := range cases {
		if got := classifyRunError(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestConfigDirFromPs(t *testing.T) {
	out := "/usr/local/bin/claude --resume abc TERM=xterm CLAUDE_CONFIG_DIR=/Users/u/.claude-profiles/work HOME=/Users/u"
	if got := configDirFromPs(out); got != "/Users/u/.claude-profiles/work" {
		t.Errorf("got %q", got)
	}
	if got := configDirFromPs("claude --resume abc HOME=/Users/u"); got != "" {
		t.Errorf("unset: got %q", got)
	}
}

func TestProfileForDir(t *testing.T) {
	h := fakeHome(t)
	p, err := createProfile("Work")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"":                                  "main",
		filepath.Join(h, ".claude"):         "main",
		"~/.claude-profiles/work":           p.ID,
		p.Dir + "/":                         p.ID,
		filepath.Join(h, ".claude-unknown"): "",
	}
	for in, want := range cases {
		if got := profileForDir(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestRunningProfileOwnProcess(t *testing.T) {
	if IsWin {
		t.Skip("no ps")
	}
	fakeHome(t)
	// this test process has no CLAUDE_CONFIG_DIR set by us unless the runner has one
	want := "main"
	if os.Getenv("CLAUDE_CONFIG_DIR") != "" {
		want = ""
	}
	if got := runningProfile(os.Getpid()); got != want {
		t.Errorf("got %q want %q", got, want)
	}
}
