package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ---------- plan usage (5-hour session, weekly) from Claude Code's status line ----------
// Claude Code passes the plan rate limits to the status line command as JSON on stdin
// (rate_limits.five_hour / seven_day: used_percentage + resets_at). `claude-perfect-ui statusline`
// saves them to usage.json, and /usage serves them to the page with the pace for each window.
// No login token is read: the numbers come from Claude Code itself.

var (
	UsageFile     = filepath.Join(Base, "usage.json")
	prevStatusCmd = filepath.Join(Base, "statusline-prev.json") // the user's own status line, run after ours
)

// window lengths, by rate_limits key; unknown keys are treated as weekly
var usageWindows = map[string]struct {
	label string
	secs  float64
	order int
}{
	"five_hour":        {"Session", 5 * 3600, 0},
	"seven_day":        {"All models", 7 * 86400, 1},
	"seven_day_opus":   {"Opus", 7 * 86400, 2},
	"seven_day_sonnet": {"Sonnet", 7 * 86400, 3},
}

// StatusLine is the status line command: save the limits, then print a line for the terminal
// (the user's own status line when there was one, otherwise a short usage summary).
func StatusLine(in io.Reader, out io.Writer) {
	raw, _ := io.ReadAll(io.LimitReader(in, 2<<20))
	var d map[string]any
	if json.Unmarshal(raw, &d) == nil {
		if rl := mp(d["rate_limits"]); len(rl) > 0 {
			saveUsage(rl, str(d["session_id"]))
		}
	}
	if cmd := previousStatusCommand(); cmd != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, "/bin/sh", "-c", cmd)
		c.Stdin, c.Stdout, c.Stderr = bytes.NewReader(raw), out, io.Discard
		if c.Run() == nil {
			return
		}
	}
	fmt.Fprint(out, statusSummary(usageInfo()))
}

// saveUsage keeps the status line's numbers per account: Claude Code runs the status line with
// the session's CLAUDE_CONFIG_DIR, and every account shares settings.json (so the status line).
func saveUsage(rl map[string]any, sid string) {
	b, err := json.Marshal(map[string]any{"rate_limits": rl, "updated": time.Now().Unix(), "session": sid})
	if err != nil {
		return
	}
	file := usageFileFor(profileIDForDir(os.Getenv("CLAUDE_CONFIG_DIR")))
	_ = os.MkdirAll(filepath.Dir(file), 0o755)
	tmp := file + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, file)
	}
}

// usageFileFor: where the status line numbers of an account are kept (main: usage.json).
func usageFileFor(id string) string {
	if id == "" || id == mainProfileID || !profileIDRx.MatchString(id) {
		return UsageFile
	}
	return strings.TrimSuffix(UsageFile, ".json") + "-" + id + ".json"
}

// profileIDForDir: the account whose config folder is dir ("" or ~/.claude: main).
func profileIDForDir(dir string) string {
	if dir == "" {
		return mainProfileID
	}
	clean := filepath.Clean(dir)
	for _, p := range loadProfiles() {
		if p.Dir != "" && filepath.Clean(p.Dir) == clean {
			return p.ID
		}
	}
	return mainProfileID
}

// usageInfo: the saved windows with pace. used and elapsed are percents of the window;
// ahead > 0 means used faster than the window passes (you may run out before it resets).
func usageInfo() map[string]any {
	res := planUsage(mainProfileID)
	res["statusline"] = statusLineState()
	// the other accounts, each with its own windows (plan limits are per account)
	var accounts []any
	for _, p := range loadProfiles() {
		if p.ID == mainProfileID {
			continue
		}
		a := planUsage(p.ID)
		a["id"], a["name"] = p.ID, p.Name
		accounts = append(accounts, a)
	}
	if accounts != nil {
		res["accounts"] = accounts
	}
	return res
}

// planUsage: one account's windows (with pace) and report extras, from its status line file and
// its last usage report; the newer numbers win.
func planUsage(id string) map[string]any {
	res := map[string]any{"windows": []any{}, "updated": 0}
	var f struct {
		RateLimits map[string]any `json:"rate_limits"`
		Updated    int64          `json:"updated"`
	}
	if b, err := os.ReadFile(usageFileFor(id)); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	if f.RateLimits == nil {
		f.RateLimits = map[string]any{}
	}
	st := planSnapshot(id)
	if st.detail != nil {
		for k, v := range detailWindows(mp(st.detail["rate_limits"])) {
			if _, have := f.RateLimits[k]; !have || st.at.Unix() > f.Updated {
				f.RateLimits[k] = v
			}
		}
		if st.at.Unix() > f.Updated {
			f.Updated = st.at.Unix()
		}
		for k, v := range usageExtras(st.detail) {
			res[k] = v
		}
	}
	if st.err != "" {
		res["report_error"] = st.err
	}
	if st.running {
		res["refreshing"] = true
		if st.detail == nil {
			res["loading"] = true
		}
	}
	res["windows"], res["updated"] = usageRows(f.RateLimits, float64(time.Now().Unix())), f.Updated
	return res
}

// usageRows: rate-limit windows as rows for the page, with pace, in display order.
func usageRows(rls map[string]any, now float64) []any {
	var ws []map[string]any
	for k, v := range rls {
		w := mp(v)
		used, ok := w["used_percentage"].(float64)
		if w == nil || !ok {
			continue
		}
		reset, _ := w["resets_at"].(float64)
		meta, known := usageWindows[k]
		if !known {
			meta.label, meta.secs, meta.order = strings.ReplaceAll(k, "_", " "), 7*86400, 9
			if l := str(w["label"]); l != "" { // a per-model weekly window (model:<name>)
				meta.label, meta.order = l, 5
			}
		}
		row := map[string]any{"key": k, "label": meta.label, "window": meta.secs, "used": round1(used), "order": meta.order}
		if reset > 0 {
			el := (now - (reset - meta.secs)) / meta.secs * 100
			if reset <= now { // the window already reset: the saved number is old news
				row["expired"] = true
				el = 100
			}
			el = math.Max(0, math.Min(100, el))
			row["resets_at"], row["elapsed"], row["ahead"] = int64(reset), round1(el), round1(used-el)
		}
		ws = append(ws, row)
	}
	sort.Slice(ws, func(i, j int) bool { return ws[i]["order"].(int) < ws[j]["order"].(int) })
	list := make([]any, len(ws))
	for i, w := range ws {
		list[i] = w
	}
	return list
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

func statusSummary(u map[string]any) string {
	var parts []string
	for _, w := range u["windows"].([]any) {
		m := w.(map[string]any)
		if m["expired"] == true {
			continue
		}
		name := map[string]string{"five_hour": "5h", "seven_day": "7d"}[str(m["key"])]
		if name == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %.0f%%", name, m["used"]))
	}
	return strings.Join(parts, " · ")
}

// ---------- settings.json: statusLine setup / removal ----------

func ourStatusCommand(bin string) string { return shQuote(bin) + " statusline" }

func isOurStatusLine(v any) bool {
	o, ok := v.(*okv)
	if !ok {
		return false
	}
	cmd, _ := o.get("command").(string)
	return strings.Contains(cmd, "claude-perfect-ui") && strings.HasSuffix(strings.TrimSpace(cmd), " statusline")
}

func statusLineState() string {
	data, _, err := readSettings(SettingsFile)
	if err != nil || data == nil || data.get("statusLine") == nil {
		return "off"
	}
	if isOurStatusLine(data.get("statusLine")) {
		return "on"
	}
	return "other"
}

func previousStatusCommand() string {
	// this file names a command we run: only trust a plain file of ours that nobody else can write
	fi, err := os.Lstat(prevStatusCmd)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o022 != 0 || !ownedByMe(fi) {
		return ""
	}
	b, err := os.ReadFile(prevStatusCmd)
	if err != nil {
		return ""
	}
	var o map[string]any
	if json.Unmarshal(b, &o) != nil || str(o["type"]) != "command" {
		return ""
	}
	return str(o["command"])
}

// SetupStatusLine points Claude Code's status line at `<bin> statusline`. A status line you
// already had is kept: it is saved and still runs (and prints) after ours. Returns
// "added", "kept" (already ours) or "wrapped" (yours runs after ours).
func SetupStatusLine(path, bin string) (string, error) {
	if path == "" {
		path = SettingsFile
	}
	if bin == "" {
		return "", errors.New("no program path")
	}
	data, raw, err := readSettings(path)
	if err != nil {
		return "", err
	}
	if data == nil {
		data = &okv{vals: map[string]any{}}
	}
	cur := data.get("statusLine")
	if isOurStatusLine(cur) {
		if o := cur.(*okv); o.get("command") == ourStatusCommand(bin) {
			return "kept", nil
		}
	}
	res := "added"
	if cur != nil && !isOurStatusLine(cur) {
		b, err := marshalNoEscape(cur)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(prevStatusCmd), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(prevStatusCmd, b, 0o600); err != nil {
			return "", err
		}
		res = "wrapped"
	}
	sl := &okv{vals: map[string]any{}}
	sl.set("type", "command")
	sl.set("command", ourStatusCommand(bin))
	if old, ok := cur.(*okv); ok && old.get("padding") != nil {
		sl.set("padding", old.get("padding"))
	}
	data.set("statusLine", sl)
	return res, writeSettings(path, raw, data)
}

// RemoveStatusLine undoes SetupStatusLine: the user's own status line comes back, or none.
func RemoveStatusLine(path string) (string, error) {
	if path == "" {
		path = SettingsFile
	}
	data, raw, err := readSettings(path)
	if err != nil || data == nil || !isOurStatusLine(data.get("statusLine")) {
		return "none", err
	}
	if b, err := os.ReadFile(prevStatusCmd); err == nil {
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		if v, err := decodeOrdered(d); err == nil {
			data.set("statusLine", v)
		}
	} else {
		data.del("statusLine")
	}
	if err := writeSettings(path, raw, data); err != nil {
		return "", err
	}
	_ = os.Remove(prevStatusCmd)
	return "removed", nil
}
