package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// ---------- full usage report from Claude Code (per-model weeks, breakdown, extra usage) ----------
// The status line only carries the 5-hour and weekly windows. Claude Code answers a `get_usage`
// control request (stream-json) with the whole report; with skip_behaviors it only reads the plan
// limits ("for callers that need only the plan rate limits, such as a usage meter"). Claude Code
// signs in itself: the viewer never reads a token. Asked at most every 5 minutes while a page
// polls /usage, or every minute when the details panel is open. Every account (profile) is asked
// under its own CLAUDE_CONFIG_DIR, so each shows its own plan limits.

const (
	usageEvery     = 5 * time.Minute
	usageEveryOpen = time.Minute
	usageMinGap    = 10 * time.Second // the refresh button: never more often than this per account
	usageTimeout   = 40 * time.Second
)

// planState: the last usage report of one account.
type planState struct {
	detail  map[string]any // rate_limits + plan, as Claude Code returned them
	at      time.Time      // when detail was read
	tried   time.Time
	running bool
	err     string
}

var (
	planMu sync.Mutex
	plans  = map[string]*planState{} // by profile id ("main" = ~/.claude)
)

// planSnapshot: a copy of one account's report state (zero value when never read).
func planSnapshot(id string) planState {
	planMu.Lock()
	defer planMu.Unlock()
	if st := plans[id]; st != nil {
		return *st
	}
	return planState{}
}

// refreshUsage starts a background read for every account whose last one is older than maxAge.
func refreshUsage(maxAge time.Duration) {
	for _, p := range loadProfiles() {
		refreshPlan(p, maxAge)
	}
}

func refreshPlan(p Profile, maxAge time.Duration) {
	planMu.Lock()
	st := plans[p.ID]
	if st == nil {
		st = &planState{}
		plans[p.ID] = st
	}
	if st.running || time.Since(st.tried) < maxAge {
		planMu.Unlock()
		return
	}
	st.running, st.tried = true, time.Now()
	planMu.Unlock()
	go func() {
		d, err := fetchUsageReport(p)
		planMu.Lock()
		defer planMu.Unlock()
		st.running = false
		if err != nil {
			st.err = runeCut(err.Error(), 160)
			return
		}
		st.detail, st.at, st.err = d, time.Now(), ""
	}()
}

func fetchUsageReport(p Profile) (map[string]any, error) {
	bin := claudeBin()
	if bin == "" {
		return nil, errors.New("claude not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), usageTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-p", "--input-format", "stream-json", "--output-format", "stream-json",
		"--verbose", "--no-session-persistence")
	cmd.Dir, cmd.Env = os.TempDir(), claudeEnv(bin, p)
	cmd.Stdin = strings.NewReader(`{"type":"control_request","request_id":"cpu-usage","request":{"subtype":"get_usage","skip_behaviors":true}}` + "\n")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if !strings.Contains(string(line), `"cpu-usage"`) {
			continue
		}
		return parseUsageReport(line)
	}
	if ctx.Err() != nil {
		return nil, errors.New("usage report timed out")
	}
	return nil, errors.New("no usage report from claude")
}

func parseUsageReport(line []byte) (map[string]any, error) {
	var msg map[string]any
	if err := json.Unmarshal(line, &msg); err != nil {
		return nil, err
	}
	r := mp(msg["response"])
	if str(r["subtype"]) == "error" {
		return nil, errors.New(runeCut(str(r["error"]), 120))
	}
	if inner := mp(r["response"]); inner != nil {
		r = inner
	}
	if r["rate_limits_available"] == false {
		return nil, errors.New("plan limits do not apply to this sign-in")
	}
	rl := mp(r["rate_limits"])
	if rl == nil {
		return nil, errors.New("no rate limits in the report")
	}
	return map[string]any{"rate_limits": rl, "plan": str(r["subscription_type"])}, nil
}

// isoUnix: an ISO time (as the report gives resets_at) to unix seconds; 0 when not a time.
func isoUnix(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	if t, err := time.Parse(time.RFC3339Nano, str(v)); err == nil {
		return float64(t.Unix())
	}
	return 0
}

// detailWindows: the report's windows as status-line shaped rate limits (used_percentage +
// resets_at), plus per-model weekly windows from model_scoped.
func detailWindows(rl map[string]any) map[string]any {
	out := map[string]any{}
	for k := range usageWindows {
		w := mp(rl[k])
		if w == nil {
			continue
		}
		u, ok := w["utilization_precise"].(float64)
		if !ok {
			if u, ok = w["utilization"].(float64); !ok {
				continue
			}
		}
		out[k] = map[string]any{"used_percentage": u, "resets_at": isoUnix(w["resets_at"])}
	}
	for _, m := range arr(rl["model_scoped"]) {
		w := mp(m)
		u, ok := w["utilization_precise"].(float64)
		if !ok {
			if u, ok = w["utilization"].(float64); !ok {
				continue
			}
		}
		if name := str(w["display_name"]); name != "" {
			out["model:"+name] = map[string]any{"used_percentage": u, "resets_at": isoUnix(w["resets_at"]), "label": name}
		}
	}
	return out
}

// usageExtras: what only the full report has, ready for the page.
func usageExtras(d map[string]any) map[string]any {
	rl := mp(d["rate_limits"])
	ex := map[string]any{"plan": d["plan"]}
	if b := mp(rl["seven_day_breakdown"]); b != nil {
		var rows []any
		for _, r := range arr(b["rows"]) {
			m := mp(r)
			rows = append(rows, map[string]any{"key": str(m["key"]), "label": str(m["display_name"]), "share": m["percent"], "of_limit": m["percent_of_limit"]})
		}
		ex["breakdown"] = rows
	}
	if e := mp(rl["extra_usage"]); e != nil {
		ex["extra"] = map[string]any{"enabled": e["is_enabled"] == true, "used": e["used_credits"], "limit": e["monthly_limit"],
			"currency": str(e["currency"]), "decimals": e["decimal_places"], "reason": str(e["disabled_reason"])}
	}
	if ms, ok := rl["model_scoped"].([]any); ok {
		ex["models_known"], ex["models"] = true, len(ms)
	}
	return ex
}
