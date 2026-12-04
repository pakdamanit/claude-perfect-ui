# Multi-profile login — design

Status: built (steps 1–8, commits 1b36595…8ebb9ea). Not yet tested by hand: terminal-tab switch in iTerm, the error strip in the UI, the real usage-limit message, and whether Claude replaces the settings.json link when it saves.

## Goal

1. Handle "not logged in" instead of failing silently.
2. Let the user keep several Claude accounts logged in, and pick which account sends
   each message — so when one account hits its usage limit, the same session continues on another.

## Decisions

- Profile is chosen **per message** (not fixed per session).
- Profiles **share everything except login** (history, settings, skills, hooks, plugins).
- Login runs **from inside the app**, falling back to an iTerm tab if needed.
- If the session is open in a terminal under another profile: **restart that tab** with the new profile.
- Users can add and log in all profiles **ahead of time** from a Profiles page.

## 1. Profiles and storage

A profile = a Claude config dir (`CLAUDE_CONFIG_DIR`). `main` is `~/.claude`.
New profiles live in `~/.claude-profiles/<name>/`:

```
~/.claude-profiles/work/
  .claude.json            real file (login + per-profile state)
  projects      -> ~/.claude/projects
  sessions      -> ~/.claude/sessions
  history.jsonl -> ~/.claude/history.jsonl
  settings.json, CLAUDE.md, skills, hooks, plugins, agents, plans -> ~/.claude/...
```

Login tokens sit in a separate Keychain entry per config dir
(`Claude Code-credentials-<hash>`), so shared files do not mix accounts.

Profile list: `~/.claude/claude-perfect-ui/profiles.json`

```json
[{"id":"main","name":"Main","dir":"~/.claude"},
 {"id":"work","name":"Work","dir":"~/.claude-profiles/work"}]
```

Email / login state is never stored; read live with `claude auth status --json`.

**Import old dirs** (e.g. `~/.claude-account1`): move its `projects/*` sessions into
`~/.claude/projects` (never overwrite), rename the old folder to `projects.bak`, create the
symlinks, add it as a profile. Login untouched. Nothing deleted.

Last profile used per session is saved in `sessmeta`; the composer dropdown defaults to it.

## 2. Sending a message

| Session state | Action |
|---|---|
| Not open in a terminal | `startBg` with `CLAUDE_CONFIG_DIR=<P>` |
| Open in terminal, same profile | type into the tab (as today) |
| Open in terminal, other profile | restart the tab with P |

Profile of a running session: read `CLAUDE_CONFIG_DIR` from `ps eww -p <pid>`; empty = `main`.
Works for sessions the user started by hand too.

Restart (`reloadSession` gets a `profile` param):
1. If busy, queue the message; restart when the turn ends.
2. Kill the process, type `cd … && CLAUDE_CONFIG_DIR=… claude --resume <sid>` in the same tab.
3. Wait for the new pid file in `sessions/`, then type the message.

`newSession` and `launch` take the selected profile and prefix `CLAUDE_CONFIG_DIR`.
Sidebar shows a small profile badge per session.

## 3. Profile management, login, errors

Settings → **Profiles**:

```
● Main    user@…      Pro · until 2 Jan   [Logout]
● Work    work@…      Max                 [Logout]
○ Test    (logged out)                     [Login]
[+ New profile]   [Import old folder]
```

- New profile: enter a name → dir + symlinks created → login starts right away.
  Users can add and log in all accounts in advance.
- Status: `claude auth status --json` for all profiles in parallel when the page opens.
- Rename / Delete. Delete only removes it from the list; the folder stays. `main` can't be deleted.

Login flow:
1. `POST /api/profiles/<id>/login` → server runs `claude auth login` with that
   `CLAUDE_CONFIG_DIR` in the background; the browser opens.
2. UI polls `status` every 2 s, up to 3 min. Done → show email.
3. If the process waits for a code or fails → open an iTerm tab with the same command.

Background errors: `bgAfter` reads the last log lines.
- Not logged in (`not logged in` / `401` / `invalid_grant`) → "Profile X is not logged in" + [Login].
- Usage limit (`usage limit` / `rate_limit`) → "X hit its limit" + one-click
  "send with <other logged-in profile>".

Composer: if the selected profile is logged out, Send is disabled and shows a Login link.

Security: tokens never leave the server; the API returns only email and plan.

## 4. Tests and build order

Build in small steps. Each step ships alone and does not break today's single-account use
(no profiles.json = only `main`, same as now).

| # | Step | Files | Tests |
|---|---|---|---|
| 1 | Profile store: load/save `profiles.json`, `main` always present, dir validation | `profiles.go` | unit: missing file → `[main]`; bad id/name rejected; path must stay under `~/.claude-profiles` |
| 2 | Create profile: make dir + symlinks; Import old dir (move sessions, never overwrite, rename to `projects.bak`) | `profiles.go` | unit in `t.TempDir()` with fake HOME: links point right; existing session not overwritten; nothing deleted |
| 3 | Auth: `status` (parallel, 5 s timeout), `login` (bg run + poll + iTerm fallback), `logout` | `profiles.go`, `server.go` | unit: parse `auth status --json` sample; manual: log in a new profile |
| 4 | Error detect in `bgAfter`: `not_logged_in` / `usage_limit` from log tail | `terminal.go` | table test with sample log lines |
| 5 | Send with profile: `startBg`, `newSession`, `launch` add `CLAUDE_CONFIG_DIR`; save last profile in `sessmeta` | `terminal.go`, `sessmeta` | unit: env built right; `main` adds no env var |
| 6 | Running-session profile (`ps eww`) + terminal restart with new profile, queue while busy | `terminal.go` | unit: parse `ps eww` output; manual: switch profile on an open iTerm session |
| 7 | UI: Profiles page in settings | `js/settings.js`, `js/ui/*`, `i18n.js` | manual |
| 8 | UI: composer profile dropdown, sidebar badge, login / limit banners | `js/ui/composer.js`, `sidebar.js` | manual |

Manual end-to-end check before release:
1. Add profile → log in → email shows.
2. Send in a background session with profile B → reply appears in the same session.
3. Same with a session open in iTerm → tab restarts under B, message typed.
4. Log out B → send → "not logged in" banner → Login works.
5. Import `~/.claude-account1` → its old sessions show in the list.

Security checks: profile id `^[a-z0-9-]{1,32}$`; no path from the client is used as-is;
API never returns tokens; Windows/Linux: same code, no `ps eww` (fallback: last saved profile).
