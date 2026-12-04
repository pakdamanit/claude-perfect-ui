#!/bin/bash
# Sign the server binary and/or the Mac app with ONE fixed local certificate.
# macOS remembers "Allow" (Automation, files, ...) per signing identity, so with a
# fixed certificate the prompts do not come back after every rebuild.
# No certificate in the keychain -> ad-hoc signing (works, but macOS asks again after each build).
#
#   scripts/sign-mac.sh                      # installed server + /Applications app
#   scripts/sign-mac.sh <file-or-.app> ...   # specific paths
set -e
IDENTITY="${CPUI_SIGN_IDENTITY:-Claude Perfect UI Local}"
if ! security find-identity -p codesigning 2>/dev/null | grep -q "\"$IDENTITY\""; then
  echo "sign-mac: no \"$IDENTITY\" certificate, using ad-hoc signing" >&2
  IDENTITY="-"
fi

sign_one() {
  local p="$1"
  [ -e "$p" ] || { echo "sign-mac: skip (missing) $p" >&2; return 0; }
  if [ -d "$p" ]; then
    codesign --force --deep --sign "$IDENTITY" --identifier com.hamed.claude-perfect-ui "$p"
  else
    # sign a copy, then swap it in: never rewrite a running binary in place
    local tmp="$p.signing.$$"
    cp -p "$p" "$tmp"
    codesign --force --sign "$IDENTITY" --identifier com.hamed.claude-perfect-ui.server "$tmp"
    mv -f "$tmp" "$p"
  fi
  echo "sign-mac: signed $p"
}

if [ $# -eq 0 ]; then
  set -- "$HOME/.claude/claude-perfect-ui/bin/claude-perfect-ui" "/Applications/Claude Perfect UI.app"
fi
for p in "$@"; do sign_one "$p"; done
