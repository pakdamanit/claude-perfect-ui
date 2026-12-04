package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUsageInfoPace(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "") // run as the main account, whatever account runs the tests
	old := UsageFile
	UsageFile = filepath.Join(t.TempDir(), "usage.json")
	t.Cleanup(func() { UsageFile = old })
	now := time.Now().Unix()
	// 5-hour window half gone (2.5h left), 30% used: 20% under pace; weekly with 1 day left, 90% used
	saveUsage(map[string]any{
		"five_hour": map[string]any{"used_percentage": 30.0, "resets_at": float64(now + 9000)},
		"seven_day": map[string]any{"used_percentage": 90.0, "resets_at": float64(now + 86400)},
	}, "s")
	ws := usageInfo()["windows"].([]any)
	if len(ws) != 2 {
		t.Fatalf("want 2 windows, got %v", ws)
	}
	five, week := ws[0].(map[string]any), ws[1].(map[string]any)
	if five["key"] != "five_hour" || five["elapsed"].(float64) < 49 || five["elapsed"].(float64) > 51 || five["ahead"].(float64) > -19 {
		t.Fatalf("five_hour pace wrong: %v", five)
	}
	if e := week["elapsed"].(float64); e < 85 || e > 86 { // 6 of 7 days
		t.Fatalf("seven_day elapsed wrong: %v", week)
	}
	if s := statusSummary(usageInfo()); s != "5h 30% · 7d 90%" {
		t.Fatalf("summary %q", s)
	}
}

func TestStatusLineSetupKeepsYours(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "") // run as the main account, whatever account runs the tests
	dir := t.TempDir()
	oldPrev, oldUsage := prevStatusCmd, UsageFile
	prevStatusCmd, UsageFile = filepath.Join(dir, "prev.json"), filepath.Join(dir, "usage.json")
	t.Cleanup(func() { prevStatusCmd, UsageFile = oldPrev, oldUsage })
	path := filepath.Join(dir, "settings.json")
	orig := `{"model":"opus","statusLine":{"type":"command","command":"echo mine","padding":0}}`
	os.WriteFile(path, []byte(orig), 0o644)

	bin := "/x/claude-perfect-ui/bin/claude-perfect-ui"
	if res, err := SetupStatusLine(path, bin); err != nil || res != "wrapped" {
		t.Fatalf("setup: %v %v", res, err)
	}
	b, _ := os.ReadFile(path)
	var s map[string]any
	json.Unmarshal(b, &s)
	sl := s["statusLine"].(map[string]any)
	if !strings.HasSuffix(sl["command"].(string), " statusline") || s["model"] != "opus" || sl["padding"] != 0.0 {
		t.Fatalf("settings after setup: %s", b)
	}
	if res, _ := SetupStatusLine(path, bin); res != "kept" {
		t.Fatalf("second setup should keep, got %s", res)
	}
	// the status line saves usage and still prints the user's own line
	var out strings.Builder
	StatusLine(strings.NewReader(`{"session_id":"s","rate_limits":{"five_hour":{"used_percentage":12,"resets_at":9999999999}}}`), &out)
	if strings.TrimSpace(out.String()) != "mine" {
		t.Fatalf("own status line not shown: %q", out.String())
	}
	if _, err := os.Stat(UsageFile); err != nil {
		t.Fatal("usage not saved")
	}
	if res, err := RemoveStatusLine(path); err != nil || res != "removed" {
		t.Fatalf("remove: %v %v", res, err)
	}
	b, _ = os.ReadFile(path)
	json.Unmarshal(b, &s)
	if s["statusLine"].(map[string]any)["command"] != "echo mine" {
		t.Fatalf("own status line not restored: %s", b)
	}
}

func TestParseUsageReport(t *testing.T) {
	line := []byte(`{"type":"control_response","response":{"subtype":"success","request_id":"cpu-usage","response":{` +
		`"subscription_type":"max","rate_limits_available":true,"rate_limits":{` +
		`"five_hour":{"utilization":81,"utilization_precise":80.6,"resets_at":"2026-12-04T18:10:00.478241+00:00"},` +
		`"seven_day":{"utilization":11,"resets_at":"2026-12-10T23:00:00+00:00"},` +
		`"model_scoped":[{"display_name":"Fable","utilization":34,"resets_at":"2026-12-10T23:00:00+00:00"}],` +
		`"seven_day_breakdown":{"rows":[{"key":"claude_code","display_name":"Claude Code","percent":100,"percent_of_limit":11}]},` +
		`"extra_usage":{"is_enabled":false,"monthly_limit":2000,"used_credits":0,"currency":"USD","decimal_places":2,"disabled_reason":"out_of_credits"}}}}}`)
	d, err := parseUsageReport(line)
	if err != nil {
		t.Fatal(err)
	}
	ws := detailWindows(mp(d["rate_limits"]))
	five := ws["five_hour"].(map[string]any)
	if five["used_percentage"] != 80.6 || five["resets_at"].(float64) != 1796407800 {
		t.Fatalf("five_hour: %v", five)
	}
	if fable := ws["model:Fable"].(map[string]any); fable["used_percentage"] != 34.0 || fable["label"] != "Fable" {
		t.Fatalf("model row: %v", ws)
	}
	ex := usageExtras(d)
	if ex["plan"] != "max" || ex["models"] != 1 || len(ex["breakdown"].([]any)) != 1 || ex["extra"].(map[string]any)["reason"] != "out_of_credits" {
		t.Fatalf("extras: %v", ex)
	}
	if _, err := parseUsageReport([]byte(`{"response":{"subtype":"error","error":"nope"}}`)); err == nil {
		t.Fatal("want error")
	}
}

func TestUsageFileFor(t *testing.T) {
	if usageFileFor("main") != UsageFile || usageFileFor("") != UsageFile || usageFileFor("../x") != UsageFile {
		t.Fatal("main and bad ids use usage.json")
	}
	if got := usageFileFor("work"); got != strings.TrimSuffix(UsageFile, ".json")+"-work.json" {
		t.Fatal(got)
	}
}
