package app

// ---------- live browser panel ----------
// The viewer runs one Chrome of its own: headless (no extra window), its own profile under
// Base/chrome (logins are kept), debug port 9222. Claude's chrome-devtools MCP is set up with
// --browserUrl http://127.0.0.1:9222, so Claude drives this same Chrome. The page connects to
// Chrome's DevTools websocket itself (allowed by --remote-allow-origins) for the live picture
// and for your clicks and keys; this file only starts Chrome, lists its tabs, and tells the
// page what Claude is doing in it (from the transcript). No model tokens are used.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const cdpPort = 9222

var (
	cdpBase   = "http://127.0.0.1:" + strconv.Itoa(cdpPort)
	cdpClient = &http.Client{Timeout: 1500 * time.Millisecond}
	browserMu sync.Mutex
	browserPS *exec.Cmd // the Chrome we started (nil: none, or someone else's)
)

func chromeBin() string {
	var cands []string
	switch runtime.GOOS {
	case "darwin":
		for _, app := range []string{"Google Chrome", "Chromium", "Microsoft Edge", "Brave Browser"} {
			cands = append(cands, "/Applications/"+app+".app/Contents/MacOS/"+app,
				filepath.Join(Home, "Applications", app+".app", "Contents", "MacOS", app))
		}
	case "windows":
		for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LocalAppData")} {
			if root != "" {
				cands = append(cands, filepath.Join(root, "Google", "Chrome", "Application", "chrome.exe"),
					filepath.Join(root, "Microsoft", "Edge", "Application", "msedge.exe"))
			}
		}
	default:
		for _, n := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser"} {
			if p, err := exec.LookPath(n); err == nil {
				cands = append(cands, p)
			}
		}
	}
	for _, c := range cands {
		if isFile(c) {
			return c
		}
	}
	return ""
}

func cdpGet(path string, out any) bool {
	r, err := cdpClient.Get(cdpBase + path)
	if err != nil {
		return false
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	return err == nil && r.StatusCode == 200 && json.Unmarshal(b, out) == nil
}

// browserStatus: is a Chrome listening on 9222, did we start it, and its tabs.
func browserStatus() map[string]any {
	var ver map[string]any
	if !cdpGet("/json/version", &ver) {
		return map[string]any{"running": false, "chrome": chromeBin() != ""}
	}
	var list []map[string]any
	cdpGet("/json/list", &list)
	tabs := []map[string]any{}
	for _, t := range list {
		if str(t["type"]) != "page" || strings.HasPrefix(str(t["url"]), "devtools://") {
			continue
		}
		tabs = append(tabs, map[string]any{"id": t["id"], "title": t["title"], "url": t["url"], "ws": t["webSocketDebuggerUrl"]})
	}
	browserMu.Lock()
	ours := browserPS != nil && browserPS.ProcessState == nil
	browserMu.Unlock()
	return map[string]any{"running": true, "ours": ours, "tabs": tabs, "version": ver["Browser"]}
}

// browserStart: start our headless Chrome (if nothing listens on 9222 yet) and wait for it.
func browserStart() (int, map[string]any) {
	if st := browserStatus(); st["running"] == true {
		return 200, st
	}
	exe := chromeBin()
	if exe == "" {
		return 404, map[string]any{"error": "no_chrome"}
	}
	browserMu.Lock()
	prof := filepath.Join(Base, "chrome")
	_ = os.MkdirAll(prof, 0o700)
	port := strconv.Itoa(Port())
	args := []string{
		"--headless=new", "--remote-debugging-port=" + strconv.Itoa(cdpPort), "--remote-debugging-address=127.0.0.1",
		"--remote-allow-origins=http://127.0.0.1:" + port + ",http://localhost:" + port,
		"--user-data-dir=" + prof, "--no-first-run", "--no-default-browser-check", "--window-size=1280,860",
		"--disable-background-timer-throttling", "--disable-renderer-backgrounding", "--disable-backgrounding-occluded-windows",
	}
	if ua := chromeUA(exe); ua != "" {
		args = append(args, "--user-agent="+ua) // headless says "HeadlessChrome": many sites block that
	}
	args = append(args, "about:blank")
	c := exec.Command(exe, args...)
	c.Stdout, c.Stderr = nil, nil
	detach(c)
	err := c.Start()
	if err == nil {
		browserPS = c
		go func() { _ = c.Wait() }()
	}
	browserMu.Unlock()
	if err != nil {
		return 500, map[string]any{"error": "start: " + runeCut(err.Error(), 120)}
	}
	for i := 0; i < 40; i++ {
		time.Sleep(150 * time.Millisecond)
		if st := browserStatus(); st["running"] == true {
			return 200, st
		}
	}
	return 504, map[string]any{"error": "chrome_slow"}
}

var chromeVerRx = regexp.MustCompile(`(\d+)\.\d+\.\d+\.\d+`)

// chromeUA: a normal desktop Chrome user agent for this Chrome's version.
func chromeUA(exe string) string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	info := filepath.Join(filepath.Dir(filepath.Dir(exe)), "Info.plist")
	b, err := os.ReadFile(info)
	if err != nil {
		return ""
	}
	i := bytes.Index(b, []byte("CFBundleShortVersionString"))
	if i < 0 {
		return ""
	}
	m := chromeVerRx.FindSubmatch(b[i:minInt(len(b), i+200)])
	if m == nil {
		return ""
	}
	return "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" + string(m[1]) + ".0.0.0 Safari/537.36"
}

// browserNewTab: open a tab (PUT /json/new) at url.
func browserNewTab(u string) (int, map[string]any) {
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = "about:blank"
	}
	req, _ := http.NewRequest(http.MethodPut, cdpBase+"/json/new?"+urlQueryEscape(u), nil)
	r, err := cdpClient.Do(req)
	if err != nil {
		return 502, map[string]any{"error": "not_running"}
	}
	r.Body.Close()
	return 200, browserStatus()
}

var cdpIDRx = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// browserCloseTab: close one tab (GET /json/close/<id>).
func browserCloseTab(id string) (int, map[string]any) {
	if !cdpIDRx.MatchString(id) {
		return 400, map[string]any{"error": "bad_id"}
	}
	r, err := cdpClient.Get(cdpBase + "/json/close/" + id)
	if err != nil {
		return 502, map[string]any{"error": "not_running"}
	}
	r.Body.Close()
	return 200, browserStatus()
}

func urlQueryEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || strings.IndexByte("-_.~:/?=&%#+@", c) >= 0 {
			b.WriteByte(c)
		} else {
			b.WriteString("%" + strings.ToUpper(strconv.FormatInt(int64(c)|0x100, 16)[1:]))
		}
	}
	return b.String()
}

// browserAutostart: start Chrome when the viewer starts, so Claude's chrome-devtools MCP
// (which connects to 9222) always finds a browser. config.json "browser_autostart": false turns it off.
func browserAutostart() {
	if v, ok := cfgMap()["browser_autostart"].(bool); ok && !v {
		return
	}
	if chromeBin() == "" {
		return
	}
	browserStart()
}

var browserToolRx = regexp.MustCompile(`(?i)chrome|playwright|browser`)

// browserActivity: the newest browser tool Claude called in this session, for the panel caption
// and to open the panel by itself. done = its result is already in the transcript.
func browserActivity(sid string) map[string]any {
	if !sid36Rx.MatchString(sid) {
		return map[string]any{}
	}
	files := sessionFiles(sid)
	if len(files) == 0 {
		return map[string]any{}
	}
	b, err := readTail(files[0], 400_000)
	if err != nil {
		return map[string]any{}
	}
	var last map[string]any
	var lastID, lastTS string
	done := map[string]bool{}
	for _, line := range bytes.Split(b, []byte("\n")) {
		if !bytes.Contains(line, []byte(`"tool_`)) {
			continue
		}
		ev, ok := decodeJSON(line)
		if !ok {
			continue
		}
		msg, _ := ev["message"].(map[string]any)
		items, _ := msg["content"].([]any)
		for _, it := range items {
			blk, _ := it.(map[string]any)
			switch str(blk["type"]) {
			case "tool_use":
				name := str(blk["name"])
				if strings.HasPrefix(name, "mcp__") && browserToolRx.MatchString(name) {
					last, lastID, lastTS = blk, str(blk["id"]), str(ev["timestamp"])
				}
			case "tool_result":
				done[str(blk["tool_use_id"])] = true
			}
		}
	}
	if last == nil {
		return map[string]any{}
	}
	name := str(last["name"])
	if i := strings.LastIndex(name, "__"); i >= 0 {
		name = name[i+2:]
	}
	return map[string]any{"id": lastID, "tool": name, "server": str(last["name"]), "input": browserArgs(last["input"]),
		"ts": lastTS, "done": done[lastID]}
}

// browserArgs: the few input fields worth showing in a caption (url, text, element), short.
func browserArgs(in any) map[string]any {
	m, _ := in.(map[string]any)
	out := map[string]any{}
	for _, k := range []string{"url", "uid", "ref", "element", "text", "value", "key", "selector", "function"} {
		if v := str(m[k]); v != "" {
			out[k] = runeCut(v, 120)
		}
	}
	return out
}
