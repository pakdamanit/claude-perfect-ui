package app

// ---------- the real command list, from Claude Code itself ----------
// Claude Code prints its full command + skill list in the first stream-json line ("init").
// We start `claude -p /cost` in the session folder (no session file is saved), read that
// line, and stop it: no model call, no tokens. It takes ~40 s (hooks run), so it runs
// behind and is saved per folder. The slash menu
// then shows exactly what Claude loads there, with the names Claude uses.

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

type ccList struct {
	At     time.Time       `json:"at"`
	Names  []string        `json:"names"`  // slash_commands: everything that runs with -p
	Skills map[string]bool `json:"skills"` // which of them are skills
	Term   map[string]bool `json:"term"`   // terminal_slash_commands: only in a terminal tab
}

var (
	ccMu     sync.Mutex
	ccCache  map[string]*ccList // by folder; saved in Base/cc-commands.json
	ccBusy   = map[string]bool{}
	ccProbeQ = make(chan struct{}, 1) // one probe at a time: each is a full claude start
)

// ccTTL: Claude's list changes only when you add skills or update Claude Code.
const ccTTL = 6 * time.Hour

func ccFile() string { return filepath.Join(Base, "cc-commands.json") }

func ccLoad() {
	if ccCache != nil {
		return
	}
	ccCache = map[string]*ccList{}
	if b, err := os.ReadFile(ccFile()); err == nil {
		_ = json.Unmarshal(b, &ccCache)
	}
}

// claudeCommandList never waits: it returns the saved list for cwd (exact = true), or the
// newest list of any folder (exact = false: good for Claude's bundled commands only), and
// starts a fresh probe behind when the saved one is missing or old.
func claudeCommandList(cwd string, prof Profile) (l *ccList, exact bool) {
	ccMu.Lock()
	defer ccMu.Unlock()
	ccLoad()
	l = ccCache[cwd]
	if (l == nil || time.Since(l.At) > ccTTL) && !ccBusy[cwd] {
		ccBusy[cwd] = true
		go func() {
			ccProbeQ <- struct{}{}
			nl := probeCommands(cwd, prof)
			<-ccProbeQ
			ccMu.Lock()
			delete(ccBusy, cwd)
			if nl != nil {
				ccCache[cwd] = nl
				if b, err := json.Marshal(ccCache); err == nil {
					_ = os.WriteFile(ccFile(), b, 0o600)
				}
			}
			ccMu.Unlock()
		}()
	}
	if l != nil {
		return l, true
	}
	for _, x := range ccCache {
		if l == nil || x.At.After(l.At) {
			l = x
		}
	}
	return l, false
}

func probeCommands(cwd string, prof Profile) *ccList {
	exe := claudeBin()
	if exe == "" || !isDir(cwd) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	// no MCP servers: they don't add slash commands we list, and waiting for them takes a minute
	c := exec.CommandContext(ctx, exe, "-p", "/cost", "--output-format", "stream-json", "--verbose",
		"--no-session-persistence", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`)
	c.Dir, c.Env = cwd, claudeEnv(exe, prof)
	out, err := c.StdoutPipe()
	if err != nil {
		return nil
	}
	if c.Start() != nil {
		return nil
	}
	defer func() { cancel(); _ = c.Wait() }()
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for sc.Scan() {
		var ev struct {
			Type, Subtype string
			Slash         []string `json:"slash_commands"`
			Term          []string `json:"terminal_slash_commands"`
			Skills        []any    `json:"skills"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil || ev.Type != "system" || ev.Subtype != "init" {
			continue
		}
		l := &ccList{At: time.Now(), Names: ev.Slash, Skills: map[string]bool{}, Term: map[string]bool{}}
		for _, s := range ev.Skills {
			if n, ok := s.(string); ok {
				l.Skills[n] = true
			} else if n := str(mp(s)["name"]); n != "" {
				l.Skills[n] = true
			}
		}
		for _, n := range ev.Term {
			l.Term[n] = true
		}
		return l
	}
	return nil
}

// termOnly: built-in commands that do nothing (or say "isn't available") in a background
// `claude -p` run. Tested with Claude Code 2.x. In a terminal tab they all work.
var termOnly = map[string]bool{
	"resume": true, "memory": true, "permissions": true, "status": true, "exit": true, "quit": true,
	"theme": true, "vim": true, "ide": true, "export": true, "add-dir": true, "hooks": true,
	"statusline": true, "rewind": true, "bashes": true, "plugin": true, "privacy-settings": true,
	"release-notes": true, "terminal-setup": true, "doctor": true, "color": true, "focus": true,
	"reload-plugins": true, "fast": true, "agents": true,
}

// cmdDesc: short help for Claude's own commands (skills bring their own description).
var cmdDesc = map[string]string{
	"loop": "Run a prompt again and again on a timer", "schedule": "Run an agent on a schedule in the cloud",
	"simplify": "Clean up the changed code", "code-review": "Review the current changes for bugs",
	"security-review": "Security review of the pending changes", "rename": "Rename this session",
	"usage": "Show plan usage", "usage-credits": "Show usage credits", "extra-usage": "Extra usage settings",
	"batch": "Run a big change in parallel", "debug": "Debug this session", "recap": "Recap this session",
	"output-style": "Pick the output style", "doctor": "Check the Claude Code install",
	"insights": "Report on your sessions", "goal": "Set a goal Claude works toward", "advisor": "Ask the advisor model",
	"autocompact": "Auto-compact settings", "import": "Import from another tool", "ultrareview": "Deep cloud review of this branch",
	"reload-skills": "Reload skills", "reload-plugins": "Reload plugins", "verify": "Verify the last change works",
	"run": "Run the app to see a change", "team-onboarding": "Onboarding guide for this repo",
	"fewer-permission-prompts": "Allow common safe commands", "update-config": "Change Claude Code settings",
	"list-agents": "List agents you can message", "color": "Set the prompt bar color", "focus": "Focus mode",
	"heapdump": "Write a memory dump", "skill-doctor": "Check your skills",
}
