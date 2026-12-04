package app

// Small helpers that read claude output: why a background run failed, and which
// profile a running session uses.

import (
	"context"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	notLoggedInRx = regexp.MustCompile(`(?i)not logged in|please run /login|invalid api key|oauth token (has )?expired|invalid_grant|authentication_error|\b401\b`)
	usageLimitRx  = regexp.MustCompile(`(?i)usage limit|limit reached|hit your limit|rate_limit_error|\b429\b|out of (extra )?usage`)
)

// classifyRunError: "not_logged_in", "usage_limit" or "" from the last lines of a run log.
// Login wins: a logged-out account can also print 401-ish limit noise.
func classifyRunError(tail string) string {
	switch {
	case notLoggedInRx.MatchString(tail):
		return "not_logged_in"
	case usageLimitRx.MatchString(tail):
		return "usage_limit"
	}
	return ""
}

// configDirFromPs pulls CLAUDE_CONFIG_DIR out of `ps eww -p <pid>` output ("" = not set).
// Paths with spaces are not supported (profile dirs never have them).
func configDirFromPs(out string) string {
	for _, f := range strings.Fields(out) {
		if v, ok := strings.CutPrefix(f, "CLAUDE_CONFIG_DIR="); ok {
			return v
		}
	}
	return ""
}

// profileForDir maps a config dir to a profile id. "" or ~/.claude = main;
// a dir not in the list = "" (unknown).
func profileForDir(dir string) string {
	if dir == "" {
		return mainProfileID
	}
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		dir = filepath.Join(Home, rest)
	}
	dir = filepath.Clean(dir)
	if dir == mainConfigDir() {
		return mainProfileID
	}
	for _, p := range loadProfiles() {
		if p.Dir == dir {
			return p.ID
		}
	}
	return ""
}

// runningProfile: profile id of a live claude process. Unix only (uses ps);
// returns "" when it can't tell, so callers fall back to the last saved profile.
func runningProfile(pid int) string {
	if IsWin || pid <= 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "eww", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	if err != nil || len(out) == 0 {
		return ""
	}
	return profileForDir(configDirFromPs(string(out)))
}
