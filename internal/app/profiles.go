package app

// Profiles: several Claude accounts side by side. A profile is a Claude config dir
// (CLAUDE_CONFIG_DIR). "main" is ~/.claude. Every other profile links its history,
// settings, skills, hooks, … to ~/.claude, so only the login (.claude.json + its own
// Keychain entry) differs. See docs/plans/2026-12-04-multi-profile-login-design.md.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

type Profile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Dir  string `json:"dir"`
}

const mainProfileID = "main"

// sharedEntries: what every profile takes from ~/.claude. Dirs are made in ~/.claude when
// missing, so no link ever points at nothing.
var sharedEntries = []struct {
	name string
	dir  bool
}{
	{"projects", true}, {"sessions", true}, {"plans", true}, {"skills", true},
	{"hooks", true}, {"plugins", true}, {"agents", true}, {"commands", true},
	{"history.jsonl", false}, {"settings.json", false}, {"CLAUDE.md", false},
}

var (
	profMu      sync.Mutex
	profileIDRx = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
	errNoProf   = errors.New("unknown profile")
)

func mainConfigDir() string        { return filepath.Join(Home, ".claude") }
func profilesRoot() string         { return filepath.Join(Home, ".claude-profiles") }
func profilesFile() string         { return filepath.Join(Base, "profiles.json") }
func mainProfile() Profile         { return Profile{ID: mainProfileID, Name: "Main", Dir: mainConfigDir()} }
func validProfileID(s string) bool { return profileIDRx.MatchString(s) }

// validProfileDir: a profile dir is ~/.claude-profiles/<x> or ~/.claude-<x> (old account
// folders). Nothing else, so a profile can never point somewhere odd.
func validProfileDir(dir string) bool {
	if dir == "" || !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return false
	}
	if filepath.Dir(dir) == profilesRoot() && validProfileID(filepath.Base(dir)) {
		return true
	}
	b := filepath.Base(dir)
	return filepath.Dir(dir) == Home && strings.HasPrefix(b, ".claude-") && b != ".claude-profiles" &&
		validProfileID(strings.TrimPrefix(b, ".claude-"))
}

func cleanProfileName(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > 40 {
		return "", false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return s, true
}

// loadProfiles: main first, then the saved ones. A missing or broken file = only main.
func loadProfiles() []Profile {
	out := []Profile{mainProfile()}
	b, err := os.ReadFile(profilesFile())
	if err != nil {
		return out
	}
	var saved []Profile
	if json.Unmarshal(b, &saved) != nil {
		return out
	}
	seen := map[string]bool{mainProfileID: true}
	for _, p := range saved {
		name, ok := cleanProfileName(p.Name)
		if !ok || !validProfileID(p.ID) || seen[p.ID] || !validProfileDir(p.Dir) {
			continue
		}
		seen[p.ID] = true
		out = append(out, Profile{ID: p.ID, Name: name, Dir: p.Dir})
	}
	return out
}

// saveProfiles writes every profile except main (main is implied).
func saveProfiles(ps []Profile) error {
	rest := []Profile{}
	for _, p := range ps {
		if p.ID != mainProfileID {
			rest = append(rest, p)
		}
	}
	b, err := json.MarshalIndent(rest, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Base, 0o755); err != nil {
		return err
	}
	tmp := profilesFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, profilesFile())
}

func profileByID(id string) (Profile, bool) {
	for _, p := range loadProfiles() {
		if p.ID == id {
			return p, true
		}
	}
	return Profile{}, false
}

// profileEnv: extra env for a claude run under this profile. main adds nothing.
func profileEnv(p Profile) []string {
	if p.ID == mainProfileID || p.Dir == "" {
		return nil
	}
	return []string{"CLAUDE_CONFIG_DIR=" + p.Dir}
}

// ---------- links ----------

// moveAside renames p to p.bak (or p.bak-<time> when taken). Never deletes.
func moveAside(p string) error {
	dst := p + ".bak"
	if _, err := os.Lstat(dst); err == nil {
		dst = p + ".bak-" + time.Now().Format("20060102-150405")
	}
	return os.Rename(p, dst)
}

// linkShared points every shared entry of dir at ~/.claude. Real files already there are
// moved to .bak first; links that already point right are left alone.
func linkShared(dir string) error {
	main := mainConfigDir()
	if filepath.Clean(dir) == main {
		return errors.New("main profile has no links")
	}
	if err := os.MkdirAll(main, 0o755); err != nil {
		return err
	}
	for _, e := range sharedEntries {
		target, p := filepath.Join(main, e.name), filepath.Join(dir, e.name)
		if e.dir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		}
		if fi, err := os.Lstat(p); err == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				if cur, _ := os.Readlink(p); cur == target {
					continue
				}
				if err := os.Remove(p); err != nil { // a link to somewhere else: drop the link only
					return err
				}
			} else if err := moveAside(p); err != nil {
				return err
			}
		}
		if err := os.Symlink(target, p); err != nil {
			return fmt.Errorf("link %s: %w", e.name, err)
		}
	}
	return nil
}

// mergeProjects moves sessions from src (an old profile's projects/) into ~/.claude/projects.
// Anything already there is kept and the copy in src stays where it is. Returns how many moved.
func mergeProjects(src string) (int, error) {
	dst := filepath.Join(mainConfigDir(), "projects")
	slugs, err := os.ReadDir(src)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	moved := 0
	for _, s := range slugs {
		if !s.IsDir() {
			continue
		}
		from, to := filepath.Join(src, s.Name()), filepath.Join(dst, s.Name())
		if err := os.MkdirAll(to, 0o755); err != nil {
			return moved, err
		}
		items, err := os.ReadDir(from)
		if err != nil {
			return moved, err
		}
		for _, it := range items {
			a, b := filepath.Join(from, it.Name()), filepath.Join(to, it.Name())
			if _, err := os.Lstat(b); err == nil {
				continue // never overwrite
			}
			if err := os.Rename(a, b); err != nil {
				return moved, err
			}
			if strings.HasSuffix(it.Name(), ".jsonl") {
				moved++
			}
		}
	}
	return moved, nil
}

// ---------- create / import / rename / remove ----------

// newProfileID: an ascii id from the name, or p2, p3, … for names with no ascii letters.
func newProfileID(name string, taken map[string]bool) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
			dash = false
		case b.Len() > 0 && !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	base := strings.Trim(b.String(), "-")
	if len(base) > 24 {
		base = strings.Trim(base[:24], "-")
	}
	if base == "" || base == mainProfileID {
		base = "p"
	}
	id := base
	for n := 2; taken[id] || id == mainProfileID || (base == "p" && id == "p"); n++ {
		id = fmt.Sprintf("%s%d", base, n)
	}
	return id
}

func takenIDs(ps []Profile) map[string]bool {
	m := map[string]bool{}
	for _, p := range ps {
		m[p.ID] = true
	}
	return m
}

func createProfile(name string) (Profile, error) {
	name, ok := cleanProfileName(name)
	if !ok {
		return Profile{}, errors.New("bad name")
	}
	profMu.Lock()
	defer profMu.Unlock()
	ps := loadProfiles()
	id := newProfileID(name, takenIDs(ps))
	dir := filepath.Join(profilesRoot(), id)
	if _, err := os.Lstat(dir); err == nil {
		return Profile{}, errors.New("folder already exists")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Profile{}, err
	}
	if err := linkShared(dir); err != nil {
		return Profile{}, err
	}
	p := Profile{ID: id, Name: name, Dir: dir}
	if err := saveProfiles(append(ps, p)); err != nil {
		return Profile{}, err
	}
	return p, nil
}

// importCandidate: an old account folder the user can add, shown by name + email (no path).
type importCandidate struct {
	Dir   string `json:"dir"`
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
}

// accountEmail: email saved in a config dir's .claude.json (fast, no claude run).
func accountEmail(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, ".claude.json"))
	if err != nil {
		return ""
	}
	var m struct {
		OAuth struct {
			Email string `json:"emailAddress"`
		} `json:"oauthAccount"`
	}
	_ = json.Unmarshal(b, &m)
	return m.OAuth.Email
}

// importCandidates: old account folders (~/.claude-<x>) not yet in the list.
func importCandidates() []importCandidate {
	have := map[string]bool{}
	for _, p := range loadProfiles() {
		have[p.Dir] = true
	}
	out := []importCandidate{}
	hits, _ := filepath.Glob(filepath.Join(Home, ".claude-*"))
	for _, h := range hits {
		// only real Claude config dirs: they hold a .claude.json (login + state)
		if fi, err := os.Stat(h); err == nil && fi.IsDir() && validProfileDir(h) && !have[h] && fileExists(filepath.Join(h, ".claude.json")) {
			out = append(out, importCandidate{Dir: h, Name: strings.TrimPrefix(filepath.Base(h), ".claude-"), Email: accountEmail(h)})
		}
	}
	return out
}

// importProfile adds an old account folder as a profile: its sessions move into
// ~/.claude/projects, its projects/ is kept as projects.bak, the links are made.
// The login inside it is not touched. Nothing is deleted.
func importProfile(dir, name string) (Profile, int, error) {
	dir = filepath.Clean(dir)
	if !validProfileDir(dir) {
		return Profile{}, 0, errors.New("bad folder")
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return Profile{}, 0, errors.New("folder not found")
	}
	if !fileExists(filepath.Join(dir, ".claude.json")) {
		return Profile{}, 0, errors.New("not a Claude account folder")
	}
	if name == "" {
		name = strings.TrimPrefix(filepath.Base(dir), ".claude-")
	}
	name, ok := cleanProfileName(name)
	if !ok {
		return Profile{}, 0, errors.New("bad name")
	}
	profMu.Lock()
	defer profMu.Unlock()
	ps := loadProfiles()
	for _, p := range ps {
		if p.Dir == dir {
			return Profile{}, 0, errors.New("already a profile")
		}
	}
	moved := 0
	proj := filepath.Join(dir, "projects")
	if fi, err := os.Lstat(proj); err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
		n, err := mergeProjects(proj)
		moved = n
		if err != nil {
			return Profile{}, moved, err
		}
	}
	if err := linkShared(dir); err != nil { // moves the old projects/ (with any skipped leftovers) to .bak
		return Profile{}, moved, err
	}
	p := Profile{ID: newProfileID(name, takenIDs(ps)), Name: name, Dir: dir}
	if err := saveProfiles(append(ps, p)); err != nil {
		return Profile{}, moved, err
	}
	return p, moved, nil
}

func renameProfile(id, name string) error {
	name, ok := cleanProfileName(name)
	if !ok {
		return errors.New("bad name")
	}
	profMu.Lock()
	defer profMu.Unlock()
	ps := loadProfiles()
	for i := range ps {
		if ps[i].ID == id {
			if id == mainProfileID {
				return errors.New("main can't be renamed")
			}
			ps[i].Name = name
			return saveProfiles(ps)
		}
	}
	return errNoProf
}

// removeProfile only takes it off the list; the folder and its login stay on disk.
func removeProfile(id string) error {
	if id == mainProfileID {
		return errors.New("main can't be removed")
	}
	profMu.Lock()
	defer profMu.Unlock()
	ps := loadProfiles()
	for i, p := range ps {
		if p.ID == id {
			return saveProfiles(append(ps[:i:i], ps[i+1:]...))
		}
	}
	return errNoProf
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}
