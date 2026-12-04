package app

// Which profile each session uses, and why its last background run failed.

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var (
	sessProfMu sync.Mutex
	runErrMu   sync.Mutex
	runErrs    = map[string]runError{} // sid -> why the last background run failed
)

type runError struct {
	Kind    string `json:"kind"`    // not_logged_in | usage_limit
	Profile string `json:"profile"` // profile the run used
	At      int64  `json:"at"`
}

func sessionProfilesFile() string { return filepath.Join(Base, "session-profiles.json") }

func savedSessionProfiles() map[string]string {
	m := map[string]string{}
	if b, err := os.ReadFile(sessionProfilesFile()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// sessionProfile: the profile a session runs with. Never picked, or the profile was
// removed = main.
func sessionProfile(sid string) Profile {
	if id := savedSessionProfiles()[sid]; id != "" {
		if p, ok := profileByID(id); ok {
			return p
		}
	}
	return mainProfile()
}

// setSessionProfile remembers the pick. main is stored too, so a later default change
// can't move a session by surprise.
func setSessionProfile(sid, id string) (Profile, error) {
	p, ok := profileByID(id)
	if !ok {
		return Profile{}, errNoProf
	}
	sessProfMu.Lock()
	defer sessProfMu.Unlock()
	m := savedSessionProfiles()
	if m[sid] == id {
		return p, nil
	}
	m[sid] = id
	b, _ := json.Marshal(m)
	if err := os.MkdirAll(Base, 0o755); err != nil {
		return p, err
	}
	tmp := sessionProfilesFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return p, err
	}
	return p, os.Rename(tmp, sessionProfilesFile())
}

// pickProfile: "" keeps the session's profile, else switches it. Bad id = error.
func pickProfile(sid, id string) (Profile, error) {
	if id == "" {
		return sessionProfile(sid), nil
	}
	return setSessionProfile(sid, id)
}

func setRunError(sid, kind, profile string) {
	runErrMu.Lock()
	defer runErrMu.Unlock()
	runErrs[sid] = runError{kind, profile, time.Now().Unix()}
}

func clearRunError(sid string) {
	runErrMu.Lock()
	defer runErrMu.Unlock()
	delete(runErrs, sid)
}

// sessionProfileInfo: GET /session-profile. {profile, error?}
func sessionProfileInfo(sid string) map[string]any {
	if !sid36Rx.MatchString(sid) {
		return map[string]any{"error": "bad session"}
	}
	out := map[string]any{"profile": sessionProfile(sid).ID}
	runErrMu.Lock()
	if e, ok := runErrs[sid]; ok {
		out["runError"] = e
	}
	runErrMu.Unlock()
	return out
}

// claudeCmd: a shell line that runs claude (args already quoted) under profile p.
func claudeCmd(p Profile, args string) string {
	line := "claude"
	if args != "" {
		line += " " + args
	}
	if len(profileEnv(p)) == 0 {
		return line
	}
	syncProfileMCP(p) // a terminal run under p gets main's MCP servers too
	if IsWin {
		return `set "CLAUDE_CONFIG_DIR=` + p.Dir + `" && ` + line
	}
	return "CLAUDE_CONFIG_DIR=" + shQuote(p.Dir) + " " + line
}

// logSize: current size of a file (0 when missing), to read only what a run adds.
func logSize(p string) int64 {
	if fi, err := os.Stat(p); err == nil {
		return fi.Size()
	}
	return 0
}

// readLogFrom: what was written to p after offset, at most the last 64 KB of it.
func readLogFrom(p string, from int64) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	end, _ := f.Seek(0, io.SeekEnd)
	if end-from > 65536 {
		from = end - 65536
	}
	if from < 0 || from > end {
		from = 0
	}
	b := make([]byte, end-from)
	n, _ := f.ReadAt(b, from)
	return string(b[:n])
}

// switchAndSend: the session is open in a terminal under another account. Wait for the
// current answer to finish, restart the tab under prof, then type the message there.
// Runs in the background; a failure shows up as runError "switch_failed".
func switchAndSend(sid string, prof Profile, text string, paths []string) {
	for i := 0; sessionBusy(sid) && i < 1800; i++ { // up to 30 min
		time.Sleep(time.Second)
	}
	old := liveSessions()[sid]
	if code, _ := restartInTab(sid, prof); code != 200 {
		setRunError(sid, "switch_failed", prof.ID)
		return
	}
	for i := 0; i < 60; i++ { // up to 30 s for the new claude to come up
		time.Sleep(500 * time.Millisecond)
		if pid := liveSessions()[sid]; pid != 0 && pid != old && sessionTty(sid) != "" {
			time.Sleep(2 * time.Second) // let its prompt box draw
			if out, _, _ := osascript(itermScript, 20*time.Second, append([]string{sessionTty(sid), text}, paths...)...); out == "ok" {
				clearRunError(sid)
				return
			}
			break
		}
	}
	setRunError(sid, "switch_failed", prof.ID)
}

// ---------- MCP servers ----------
// User and per-project MCP servers live in .claude.json, next to the login, so that file
// can't be shared. Before any claude run under a profile we copy main's MCP entries into
// the profile's .claude.json (main wins on the same name; the profile's own extra servers
// stay; nothing else in the file is touched).

var mcpSyncMu sync.Mutex

func mainClaudeJSON() string { return filepath.Join(Home, ".claude.json") }

// mergeMCP copies the "mcpServers" maps of src (top level and per project) into dst.
// Returns true when dst changed.
func mergeMCP(dst, src map[string]json.RawMessage) bool {
	changed := mergeServers(dst, src)
	var sp map[string]map[string]json.RawMessage
	if json.Unmarshal(src["projects"], &sp) != nil || len(sp) == 0 {
		return changed
	}
	var dp map[string]map[string]json.RawMessage
	_ = json.Unmarshal(dst["projects"], &dp)
	if dp == nil {
		dp = map[string]map[string]json.RawMessage{}
	}
	pchanged := false
	for path, proj := range sp {
		if len(proj["mcpServers"]) == 0 || string(proj["mcpServers"]) == "{}" {
			continue
		}
		if dp[path] == nil {
			dp[path] = map[string]json.RawMessage{}
		}
		if mergeServers(dp[path], proj) {
			pchanged = true
		}
	}
	if pchanged {
		b, _ := json.Marshal(dp)
		dst["projects"] = b
	}
	return changed || pchanged
}

// mergeServers: dst["mcpServers"] gets every server of src["mcpServers"].
func mergeServers(dst, src map[string]json.RawMessage) bool {
	var s, d map[string]json.RawMessage
	if json.Unmarshal(src["mcpServers"], &s) != nil || len(s) == 0 {
		return false
	}
	_ = json.Unmarshal(dst["mcpServers"], &d)
	if d == nil {
		d = map[string]json.RawMessage{}
	}
	changed := false
	for k, v := range s {
		if string(d[k]) != string(v) {
			d[k] = v
			changed = true
		}
	}
	if changed {
		b, _ := json.Marshal(d)
		dst["mcpServers"] = b
	}
	return changed
}

// syncProfileMCP brings main's MCP servers into profile p. Best effort: any read or
// parse problem just skips (a claude run may be writing the file at that moment).
func syncProfileMCP(p Profile) {
	if p.ID == mainProfileID || p.Dir == "" {
		return
	}
	mcpSyncMu.Lock()
	defer mcpSyncMu.Unlock()
	sb, err := os.ReadFile(mainClaudeJSON())
	if err != nil {
		return
	}
	var src map[string]json.RawMessage
	if json.Unmarshal(sb, &src) != nil {
		return
	}
	dstPath := filepath.Join(p.Dir, ".claude.json")
	dst := map[string]json.RawMessage{}
	if db, err := os.ReadFile(dstPath); err == nil {
		if json.Unmarshal(db, &dst) != nil {
			return // never overwrite a file we can't read
		}
	} else if !os.IsNotExist(err) {
		return
	}
	if !mergeMCP(dst, src) {
		return
	}
	b, err := json.MarshalIndent(dst, "", "  ")
	if err != nil {
		return
	}
	tmp := dstPath + ".cpui-tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, dstPath)
	}
}
