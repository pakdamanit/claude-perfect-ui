package app

import (
	"os"
	"path/filepath"
	"testing"
)

const testSid = "11111111-2222-3333-4444-555555555555"

func TestSessionProfilePickAndFallback(t *testing.T) {
	fakeHome(t)
	if p := sessionProfile(testSid); p.ID != "main" {
		t.Fatalf("default: %q", p.ID)
	}
	w, _ := createProfile("Work")
	if _, err := pickProfile(testSid, "nope"); err == nil {
		t.Error("unknown profile accepted")
	}
	if p, err := pickProfile(testSid, w.ID); err != nil || p.ID != w.ID {
		t.Fatalf("pick: %v %v", p, err)
	}
	if p, _ := pickProfile(testSid, ""); p.ID != w.ID {
		t.Errorf("empty pick changed profile to %q", p.ID)
	}
	_ = removeProfile(w.ID)
	if p := sessionProfile(testSid); p.ID != "main" {
		t.Errorf("removed profile: got %q", p.ID)
	}
}

func TestClaudeCmd(t *testing.T) {
	if got := claudeCmd(mainProfile(), "--resume x"); got != "claude --resume x" {
		t.Errorf("main: %q", got)
	}
	p := Profile{ID: "w", Dir: "/Users/a b/.claude-profiles/w"}
	want := "CLAUDE_CONFIG_DIR='/Users/a b/.claude-profiles/w' claude"
	if IsWin {
		want = `set "CLAUDE_CONFIG_DIR=/Users/a b/.claude-profiles/w" && claude`
	}
	if got := claudeCmd(p, ""); got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestReadLogFrom(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.log")
	_ = os.WriteFile(p, []byte("old run\n"), 0o644)
	from := logSize(p)
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("Not logged in · Please run /login\n")
	f.Close()
	got := readLogFrom(p, from)
	if got != "Not logged in · Please run /login\n" || classifyRunError(got) != "not_logged_in" {
		t.Errorf("got %q", got)
	}
	if logSize(p+".missing") != 0 || readLogFrom(p+".missing", 0) != "" {
		t.Error("missing file")
	}
}

func TestRunErrorInfo(t *testing.T) {
	fakeHome(t)
	setRunError(testSid, "usage_limit", "main")
	info := sessionProfileInfo(testSid)
	if e, ok := info["runError"].(runError); !ok || e.Kind != "usage_limit" {
		t.Fatalf("got %+v", info)
	}
	clearRunError(testSid)
	if _, ok := sessionProfileInfo(testSid)["runError"]; ok {
		t.Error("not cleared")
	}
	if sessionProfileInfo("bad")["error"] == nil {
		t.Error("bad sid accepted")
	}
}
