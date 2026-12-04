package app

// Login state of each profile, and the /profiles API. Tokens never leave this process:
// we only run `claude auth …` and pass on email + plan.

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type AuthStatus struct {
	LoggedIn bool   `json:"loggedIn"`
	Email    string `json:"email,omitempty"`
	Plan     string `json:"plan,omitempty"`
	Org      string `json:"org,omitempty"`
	Expires  string `json:"expires,omitempty"`
	Error    string `json:"error,omitempty"`
}

// parseAuthStatus reads `claude auth status --json`. Only safe fields are kept.
func parseAuthStatus(b []byte) AuthStatus {
	var m struct {
		LoggedIn         bool   `json:"loggedIn"`
		Email            string `json:"email"`
		SubscriptionType string `json:"subscriptionType"`
		OrgName          string `json:"orgName"`
		LoginExpiresAt   string `json:"loginExpiresAt"`
	}
	if i := strings.IndexByte(string(b), '{'); i > 0 { // skip any warning lines before the JSON
		b = b[i:]
	}
	if json.Unmarshal(b, &m) != nil {
		return AuthStatus{Error: "bad status output"}
	}
	return AuthStatus{LoggedIn: m.LoggedIn, Email: m.Email, Plan: m.SubscriptionType, Org: m.OrgName, Expires: m.LoginExpiresAt}
}

// claudeEnv: env for any claude child run: our env without proxy/PATH, the login shell's
// proxy settings, PATH with claude's folder first, and the profile's config dir.
func claudeEnv(exe string, p Profile) []string {
	env := []string{}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !proxyKeys[k] && k != "PATH" && k != "CLAUDE_CONFIG_DIR" {
			env = append(env, kv)
		}
	}
	for k, v := range shellProxyEnv() {
		env = append(env, k+"="+v)
	}
	env = append(env, "PATH="+filepath.Dir(exe)+string(os.PathListSeparator)+os.Getenv("PATH"))
	syncProfileMCP(p) // MCP servers come from main's .claude.json
	return append(env, profileEnv(p)...)
}

func profileStatus(p Profile) AuthStatus {
	exe := claudeBin()
	if exe == "" {
		return AuthStatus{Error: "no_claude"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, exe, "auth", "status", "--json")
	c.Env, c.Dir = claudeEnv(exe, p), Home
	out, _ := c.Output() // exits non-zero when logged out; the JSON is still there
	return parseAuthStatus(out)
}

// ---------- login runs ----------

type loginRun struct {
	cmd     *exec.Cmd
	started time.Time
	done    bool
	failed  bool
}

var (
	loginMu   sync.Mutex
	loginRuns = map[string]*loginRun{} // profile id -> running `claude auth login`
)

const loginWait = 3 * time.Minute

// startLogin runs `claude auth login` for p with no terminal; it opens the browser.
// The page polls status. If it can't finish here, the page offers the terminal way.
func startLogin(p Profile) (int, map[string]any) {
	exe := claudeBin()
	if exe == "" {
		return 409, map[string]any{"error": "no_claude"}
	}
	loginMu.Lock()
	defer loginMu.Unlock()
	if r := loginRuns[p.ID]; r != nil && !r.done && time.Since(r.started) < loginWait {
		return 200, map[string]any{"ok": true, "state": "running"}
	}
	logdir := filepath.Join(Base, "bg")
	_ = os.MkdirAll(logdir, 0o755)
	log, err := os.OpenFile(filepath.Join(logdir, "login-"+p.ID+".log"), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return 500, map[string]any{"error": err.Error()}
	}
	c := exec.Command(exe, "auth", "login")
	c.Env, c.Dir, c.Stdout, c.Stderr = claudeEnv(exe, p), Home, log, log
	detach(c)
	if err := c.Start(); err != nil {
		log.Close()
		return 500, map[string]any{"error": runeCut(err.Error(), 120)}
	}
	r := &loginRun{cmd: c, started: time.Now()}
	loginRuns[p.ID] = r
	go func() {
		err := c.Wait()
		log.Close()
		loginMu.Lock()
		r.done, r.failed = true, err != nil
		loginMu.Unlock()
	}()
	go func() { // never leave a login hanging
		time.Sleep(loginWait)
		loginMu.Lock()
		defer loginMu.Unlock()
		if !r.done && r.cmd.Process != nil {
			_ = r.cmd.Process.Kill()
		}
	}()
	return 200, map[string]any{"ok": true, "state": "running"}
}

// loginState: "" (none), "running", "done", "failed" (page shows the terminal button).
func loginState(id string) string {
	loginMu.Lock()
	defer loginMu.Unlock()
	r := loginRuns[id]
	switch {
	case r == nil:
		return ""
	case !r.done:
		return "running"
	case r.failed:
		return "failed"
	}
	return "done"
}

// loginInTerminal: the fallback. Opens a terminal running the login for this profile.
func loginInTerminal(p Profile) (int, map[string]any) {
	cmd := "claude auth login"
	if env := profileEnv(p); len(env) > 0 {
		cmd = "CLAUDE_CONFIG_DIR=" + shQuote(p.Dir) + " " + cmd
		if IsWin {
			cmd = "set " + env[0] + " && claude auth login"
		}
	}
	if ok, info := openTerminalWith(Home, cmd); !ok {
		return 500, map[string]any{"error": info}
	}
	return 200, map[string]any{"ok": true}
}

func logoutProfile(p Profile) (int, map[string]any) {
	exe := claudeBin()
	if exe == "" {
		return 409, map[string]any{"error": "no_claude"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, exe, "auth", "logout")
	c.Env, c.Dir = claudeEnv(exe, p), Home
	if out, err := c.CombinedOutput(); err != nil {
		return 500, map[string]any{"error": runeCut(strings.TrimSpace(string(out)), 200)}
	}
	return 200, map[string]any{"ok": true}
}

// ---------- /profiles API ----------

// profilesList: GET /profiles. With status=1 it also asks each profile's login state
// (all at once, a few seconds at most).
func profilesList(withStatus bool) map[string]any {
	ps := loadProfiles()
	items := make([]map[string]any, len(ps))
	var wg sync.WaitGroup
	for i, p := range ps {
		items[i] = map[string]any{"id": p.ID, "name": p.Name, "dir": p.Dir, "login": loginState(p.ID)}
		if withStatus {
			wg.Add(1)
			go func(i int, p Profile) {
				defer wg.Done()
				st := profileStatus(p)
				loginMu.Lock()
				items[i]["auth"] = st
				loginMu.Unlock()
			}(i, p)
		}
	}
	wg.Wait()
	return map[string]any{"items": items, "importable": importCandidates()}
}

// profilesPost: POST /profiles {op, id, name, dir}.
func profilesPost(body map[string]any) (int, map[string]any) {
	op, id, name := str(body["op"]), str(body["id"]), str(body["name"])
	switch op {
	case "create":
		p, err := createProfile(name)
		if err != nil {
			return 400, map[string]any{"error": err.Error()}
		}
		return 200, map[string]any{"ok": true, "profile": p}
	case "import":
		p, moved, err := importProfile(str(body["dir"]), name)
		if err != nil {
			return 400, map[string]any{"error": err.Error(), "moved": moved}
		}
		return 200, map[string]any{"ok": true, "profile": p, "moved": moved}
	case "rename":
		if err := renameProfile(id, name); err != nil {
			return 400, map[string]any{"error": err.Error()}
		}
		return 200, map[string]any{"ok": true}
	case "remove":
		if err := removeProfile(id); err != nil {
			return 400, map[string]any{"error": err.Error()}
		}
		return 200, map[string]any{"ok": true}
	}
	p, ok := profileByID(id)
	if !ok {
		return 404, map[string]any{"error": errNoProf.Error()}
	}
	switch op {
	case "status":
		return 200, map[string]any{"ok": true, "auth": profileStatus(p), "login": loginState(p.ID)}
	case "login":
		return startLogin(p)
	case "login-terminal":
		return loginInTerminal(p)
	case "logout":
		return logoutProfile(p)
	}
	return 400, map[string]any{"error": "bad op"}
}
