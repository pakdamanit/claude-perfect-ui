package app

import (
	"os"
	"path/filepath"
	"testing"
)

// fakeHome points Home and Base at a temp dir for one test.
func fakeHome(t *testing.T) string {
	t.Helper()
	h := t.TempDir()
	oldH, oldB := Home, Base
	Home, Base = h, filepath.Join(h, ".claude", "claude-perfect-ui")
	t.Cleanup(func() { Home, Base = oldH, oldB })
	if err := os.MkdirAll(filepath.Join(h, ".claude", "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	return h
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadProfilesDefaultsToMain(t *testing.T) {
	fakeHome(t)
	ps := loadProfiles()
	if len(ps) != 1 || ps[0].ID != "main" {
		t.Fatalf("got %+v", ps)
	}
	write(t, profilesFile(), "not json")
	if ps := loadProfiles(); len(ps) != 1 {
		t.Fatalf("broken file: got %+v", ps)
	}
}

func TestLoadProfilesDropsBadEntries(t *testing.T) {
	h := fakeHome(t)
	good := filepath.Join(h, ".claude-profiles", "work")
	write(t, profilesFile(), `[
	 {"id":"work","name":"Work","dir":"`+good+`"},
	 {"id":"work","name":"Dup","dir":"`+good+`"},
	 {"id":"main","name":"Fake main","dir":"`+good+`"},
	 {"id":"Bad ID","name":"x","dir":"`+good+`"},
	 {"id":"etc","name":"x","dir":"/etc"},
	 {"id":"esc","name":"x","dir":"`+h+`/.claude-profiles/../../x"},
	 {"id":"old","name":"Old","dir":"`+h+`/.claude-account1"}
	]`)
	ps := loadProfiles()
	ids := []string{}
	for _, p := range ps {
		ids = append(ids, p.ID)
	}
	if len(ps) != 3 || ps[1].ID != "work" || ps[2].ID != "old" {
		t.Fatalf("got %v", ids)
	}
}

func TestValidProfileDir(t *testing.T) {
	h := fakeHome(t)
	ok := []string{h + "/.claude-profiles/a1", h + "/.claude-account2"}
	bad := []string{"", "rel/path", h + "/.claude", h + "/.claude-profiles", h + "/.claude-profiles/a/b",
		h + "/.claude-profiles/../x", h + "/.ssh", h + "/.claude-Bad", "/tmp/.claude-x"}
	for _, d := range ok {
		if !validProfileDir(d) {
			t.Errorf("want ok: %s", d)
		}
	}
	for _, d := range bad {
		if validProfileDir(d) {
			t.Errorf("want bad: %s", d)
		}
	}
}

func TestNewProfileID(t *testing.T) {
	taken := map[string]bool{"work": true}
	cases := map[string]string{"Work": "work2", "My Acc!": "my-acc", "کاری": "p2", "main": "p2", "x--y": "x-y"}
	for name, want := range cases {
		if got := newProfileID(name, taken); got != want {
			t.Errorf("%q: got %q want %q", name, got, want)
		}
	}
}

func TestCreateProfileLinksEverything(t *testing.T) {
	h := fakeHome(t)
	write(t, filepath.Join(h, ".claude", "settings.json"), "{}")
	p, err := createProfile("Work")
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "work" || p.Dir != filepath.Join(h, ".claude-profiles", "work") {
		t.Fatalf("got %+v", p)
	}
	for _, e := range sharedEntries {
		link := filepath.Join(p.Dir, e.name)
		got, err := os.Readlink(link)
		if err != nil || got != filepath.Join(h, ".claude", e.name) {
			t.Errorf("%s -> %q (%v)", e.name, got, err)
		}
	}
	if ps := loadProfiles(); len(ps) != 2 || ps[1].ID != "work" {
		t.Fatalf("not saved: %+v", ps)
	}
	if _, err := createProfile("  "); err == nil {
		t.Error("empty name accepted")
	}
	// running it twice on the same dir is safe
	if err := linkShared(p.Dir); err != nil {
		t.Fatal(err)
	}
}

func TestImportMovesSessionsWithoutOverwrite(t *testing.T) {
	h := fakeHome(t)
	old := filepath.Join(h, ".claude-account1")
	main := filepath.Join(h, ".claude", "projects", "-x")
	write(t, filepath.Join(main, "same.jsonl"), "MAIN")
	write(t, filepath.Join(old, "projects", "-x", "same.jsonl"), "OLD")
	write(t, filepath.Join(old, "projects", "-x", "new.jsonl"), "NEW")
	write(t, filepath.Join(old, "projects", "-y", "b.jsonl"), "B")
	write(t, filepath.Join(old, "settings.json"), `{"old":1}`)
	const login = `{"oauthAccount":{"emailAddress":"a1@x"}}`
	write(t, filepath.Join(old, ".claude.json"), login)
	write(t, filepath.Join(h, ".claude-tmp", "projects", "-z", "z.jsonl"), "Z") // a copy, not an account

	if _, _, err := importProfile(filepath.Join(h, ".claude-tmp"), ""); err == nil {
		t.Error("non-account folder imported")
	}

	if c := importCandidates(); len(c) != 1 || c[0].Dir != old || c[0].Name != "account1" || c[0].Email != "a1@x" {
		t.Fatalf("candidates %v", c)
	}
	p, moved, err := importProfile(old, "")
	if err != nil {
		t.Fatal(err)
	}
	if moved != 2 || p.Name != "account1" || p.ID != "account1" {
		t.Fatalf("moved=%d p=%+v", moved, p)
	}
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	if read(filepath.Join(main, "same.jsonl")) != "MAIN" {
		t.Error("main session was overwritten")
	}
	if read(filepath.Join(main, "new.jsonl")) != "NEW" || read(filepath.Join(h, ".claude", "projects", "-y", "b.jsonl")) != "B" {
		t.Error("sessions not moved")
	}
	if read(filepath.Join(old, "projects.bak", "-x", "same.jsonl")) != "OLD" {
		t.Error("skipped session lost")
	}
	if read(filepath.Join(old, "settings.json.bak")) != `{"old":1}` {
		t.Error("old settings lost")
	}
	if read(filepath.Join(old, ".claude.json")) != login {
		t.Error("login touched")
	}
	if _, _, err := importProfile(old, ""); err == nil {
		t.Error("double import accepted")
	}
	if len(importCandidates()) != 0 {
		t.Error("imported dir still a candidate")
	}
}

func TestRenameRemove(t *testing.T) {
	fakeHome(t)
	p, _ := createProfile("Work")
	if renameProfile("main", "X") == nil || removeProfile("main") == nil {
		t.Error("main changed")
	}
	if err := renameProfile(p.ID, "Job"); err != nil {
		t.Fatal(err)
	}
	if got, _ := profileByID(p.ID); got.Name != "Job" {
		t.Errorf("name %q", got.Name)
	}
	if err := removeProfile(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := profileByID(p.ID); ok {
		t.Error("still listed")
	}
	if _, err := os.Stat(p.Dir); err != nil {
		t.Error("folder was deleted")
	}
}

func TestProfileEnv(t *testing.T) {
	if profileEnv(mainProfile()) != nil {
		t.Error("main adds env")
	}
	e := profileEnv(Profile{ID: "w", Dir: "/h/.claude-profiles/w"})
	if len(e) != 1 || e[0] != "CLAUDE_CONFIG_DIR=/h/.claude-profiles/w" {
		t.Errorf("got %v", e)
	}
}

func TestParseAuthStatus(t *testing.T) {
	in := "warning: something\n" + `{"loggedIn":true,"email":"a@b.c","subscriptionType":"max","orgName":"O",
	 "loginExpiresAt":"2027-01-02T03:54:07.130Z","orgId":"secret-ish","apiKey":"sk-x"}`
	got := parseAuthStatus([]byte(in))
	want := AuthStatus{LoggedIn: true, Email: "a@b.c", Plan: "max", Org: "O", Expires: "2027-01-02T03:54:07.130Z"}
	if got != want {
		t.Errorf("got %+v", got)
	}
	if st := parseAuthStatus([]byte(`{"loggedIn":false,"loginExpiresAt":null}`)); st.LoggedIn || st.Error != "" {
		t.Errorf("logged out: %+v", st)
	}
	if st := parseAuthStatus(nil); st.Error == "" {
		t.Error("empty output gave no error")
	}
}
