package app

import (
	"os"
	"path/filepath"
	"testing"
)

// Without a readable iTerm2 screen, an open AskUserQuestion / ExitPlanMode call is shown
// from the transcript, read-only; one that already has its tool_result is not.
func TestTranscriptDialog(t *testing.T) {
	old := ProjectsDir
	ProjectsDir = t.TempDir()
	t.Cleanup(func() { ProjectsDir = old })
	dir := filepath.Join(ProjectsDir, "-tmp-proj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const sid = "11111111-2222-3333-4444-555555555555"
	write := func(lines string) {
		if err := os.WriteFile(filepath.Join(dir, sid+".jsonl"), []byte(lines), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ask := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"tu1","name":"AskUserQuestion","input":{"questions":[` +
		`{"question":"Which layout?","header":"Layout","multiSelect":false,"options":[` +
		`{"label":"Sidebar","description":"Fixed on the left"},{"label":"Top bar","description":"Navigation at the top"}]}]}}]}}` + "\n"

	write(ask)
	d := transcriptDialog(sid)
	if d == nil {
		t.Fatal("want a dialog for an open question")
	}
	if d["kind"] != "ask" || d["question"] != "Which layout?" || d["readonly"] != true || d["pending"] != true {
		t.Fatalf("wrong dialog: %v", d)
	}
	opts, _ := d["options"].([]map[string]any)
	if len(opts) != 2 || opts[0]["label"] != "Sidebar" || opts[1]["desc"] != "Navigation at the top" || opts[1]["n"] != 2 {
		t.Fatalf("wrong options: %v", opts)
	}
	if s, _ := d["sig"].(string); len(s) != 16 {
		t.Fatalf("bad sig %q", s)
	}

	write(ask + `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu1","content":"Sidebar"}]}}` + "\n")
	if d := transcriptDialog(sid); d != nil {
		t.Fatalf("answered question still shown: %v", d)
	}

	write(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"tu2","name":"ExitPlanMode","input":{"plan":"# Plan\n1. Do it"}}]}}` + "\n")
	if d := transcriptDialog(sid); d == nil || d["kind"] != "plan" {
		t.Fatalf("want a plan dialog, got %v", d)
	}
}
