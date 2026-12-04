#!/usr/bin/env bash
# Offline English -> Farsi translator for Claude Perfect UI (macOS / Linux).
#
#   translator/install.sh               install or update (re-run any time)
#   translator/install.sh --uninstall   stop and remove the service (keeps the model)
#   translator/install.sh --purge       uninstall and delete the model, venv and cache
#
# Runs a local open-source model (quickmt en->fa on CTranslate2, CC-BY-4.0) as a background
# service on 127.0.0.1:8789. The model is downloaded once; after that nothing leaves your machine.
set -euo pipefail

SRC="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
HOME_DIR="${FA_TRANSLATOR_HOME:-$HOME/.claude/claude-perfect-ui/translator}"
VENV="$HOME_DIR/venv"
# quickmt en-fa: FLORES-200 en->fa chrF 54.1 / BLEU 26.2 (NLLB-200 600M: 49.6 / 20.6), ~400 MB
MODEL_NAME="quickmt-en-fa"
MODEL_DIR="$HOME_DIR/models/$MODEL_NAME"
MODEL_URL="https://huggingface.co/quickmt/quickmt-en-fa/resolve/main"
MODEL_SHA256="ed71bb84740363f63d21a2b626e6b3440e39e5653d21768d4a59f30cd8eb73f1"   # model.bin
MODEL_FILES="config.json source_vocabulary.json target_vocabulary.json src.spm.model tgt.spm.model"
PORT="${FA_TRANSLATOR_PORT:-8789}"
VIEWER_PORT="${RTL_VIEWER_PORT:-8787}"
LOG="$HOME_DIR/translator.log"
LABEL="com.claude-perfect-ui.translator"
PLIST="$HOME/Library/LaunchAgents/$LABEL.plist"
UNIT="claude-perfect-ui-translator"
UNIT_FILE="$HOME/.config/systemd/user/$UNIT.service"

ok()   { printf '  \033[32m✔\033[0m %s\n' "$*"; }
info() { printf '  \033[36m•\033[0m %s\n' "$*"; }
die()  { printf '  \033[31m✘\033[0m %s\n' "$*" >&2; exit 1; }

MODE=install
case "${1:-}" in
  --uninstall) MODE=uninstall ;;
  --purge) MODE=purge ;;
  "") ;;
  *) die "Unknown option: $1 (use --uninstall or --purge)" ;;
esac
OS="$(uname -s)"

stop_service() {
  if [ "$OS" = Darwin ]; then
    launchctl bootout "gui/$(id -u)/$LABEL" 2>/dev/null || true
    rm -f "$PLIST"
  elif command -v systemctl >/dev/null 2>&1; then
    systemctl --user disable --now "$UNIT.service" 2>/dev/null || true
    rm -f "$UNIT_FILE"; systemctl --user daemon-reload 2>/dev/null || true
  fi
}

if [ "$MODE" != install ]; then
  echo; echo "🧹 Removing the Farsi translator"
  stop_service; ok "Service stopped and removed"
  if [ "$MODE" = purge ]; then rm -rf "$HOME_DIR"; ok "Deleted $HOME_DIR"
  else info "Model and cache kept in $HOME_DIR (use --purge to delete)"; fi
  exit 0
fi

echo; echo "🌙 Installing the offline Farsi translator"

# ---------- 1. python ----------
PY=""
for p in "${PYTHON:-}" /opt/homebrew/bin/python3 /usr/local/bin/python3 python3; do
  [ -n "$p" ] && "$p" -c 'import sys; sys.exit(sys.version_info < (3, 9))' 2>/dev/null && { PY="$p"; break; }
done
[ -n "$PY" ] || die "Python 3.9+ is needed (macOS: brew install python)."
mkdir -p "$HOME_DIR/models"
if [ ! -x "$VENV/bin/python" ]; then "$PY" -m venv "$VENV"; ok "Created $VENV"; fi
"$VENV/bin/pip" install -q --disable-pip-version-check -r "$SRC/requirements.txt"
ok "Packages ready (CTranslate2, SentencePiece)"

# ---------- 2. model (one download, ~400 MB; checked against its published SHA-256) ----------
sha() { shasum -a 256 "$1" 2>/dev/null | cut -d' ' -f1 || sha256sum "$1" | cut -d' ' -f1; }
if [ -f "$MODEL_DIR/model.bin" ] && [ "$(sha "$MODEL_DIR/model.bin")" = "$MODEL_SHA256" ]; then
  ok "Model already present"
else
  mkdir -p "$MODEL_DIR"
  for f in $MODEL_FILES; do
    curl -fsSL --retry 3 --max-time 300 -o "$MODEL_DIR/$f" "$MODEL_URL/$f" || die "Download of $f failed. Check your network."
  done
  info "Downloading the en→fa model (one time, ~400 MB) …"
  got=""
  for _ in 1 2 3; do   # resume a broken download; a wrong checksum starts over
    curl -fL --retry 3 -C - -o "$MODEL_DIR/model.bin.part" "$MODEL_URL/model.bin" || { sleep 3; continue; }
    if [ "$(sha "$MODEL_DIR/model.bin.part")" = "$MODEL_SHA256" ]; then got=1; break; fi
    rm -f "$MODEL_DIR/model.bin.part"
  done
  [ -n "$got" ] || die "Model download failed or was corrupted. Run install.sh again."
  mv -f "$MODEL_DIR/model.bin.part" "$MODEL_DIR/model.bin"
  ok "Model installed in $MODEL_DIR"
fi

# ---------- 3. tests ----------
(cd "$SRC" && "$VENV/bin/python" -m unittest discover -s tests -t . -q 2>&1 | tail -1) | grep -q OK \
  && ok "Self-test passed" || die "Self-test failed: cd \"$SRC\" && \"$VENV/bin/python\" -m unittest discover -s tests -t ."

# ---------- 4. service ----------
stop_service
if [ "$OS" = Darwin ]; then
  mkdir -p "$(dirname "$PLIST")"
  cat >"$PLIST" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key><string>$LABEL</string>
    <key>ProgramArguments</key>
    <array><string>$VENV/bin/python</string><string>-m</string><string>fa_translator</string></array>
    <key>WorkingDirectory</key><string>$SRC</string>
    <key>EnvironmentVariables</key>
    <dict>
        <key>FA_TRANSLATOR_PORT</key><string>$PORT</string>
        <key>RTL_VIEWER_PORT</key><string>$VIEWER_PORT</string>
        <key>FA_TRANSLATOR_HOME</key><string>$HOME_DIR</string>
    </dict>
    <key>RunAtLoad</key><true/>
    <key>KeepAlive</key><true/>
    <key>ProcessType</key><string>Background</string>
    <key>StandardOutPath</key><string>$LOG</string>
    <key>StandardErrorPath</key><string>$LOG</string>
</dict>
</plist>
PLIST
  for i in 1 2 3 4 5; do launchctl bootstrap "gui/$(id -u)" "$PLIST" 2>/dev/null && break; sleep 1; done
  ok "Service running (launchd: $LABEL)"
else
  mkdir -p "$(dirname "$UNIT_FILE")"
  cat >"$UNIT_FILE" <<UNITEOF
[Unit]
Description=Claude Perfect UI offline Farsi translator

[Service]
ExecStart=$VENV/bin/python -m fa_translator
WorkingDirectory=$SRC
Environment=FA_TRANSLATOR_PORT=$PORT RTL_VIEWER_PORT=$VIEWER_PORT FA_TRANSLATOR_HOME=$HOME_DIR
Restart=always
RestartSec=3
StandardOutput=append:$LOG
StandardError=append:$LOG

[Install]
WantedBy=default.target
UNITEOF
  systemctl --user daemon-reload && systemctl --user enable -q --now "$UNIT.service"
  ok "Service running (systemd --user: $UNIT)"
fi

# ---------- 5. health check ----------
for _ in $(seq 1 60); do
  curl -fsS --max-time 1 "http://127.0.0.1:$PORT/health" >/dev/null 2>&1 && {
    ok "Translator is up at http://127.0.0.1:$PORT"
    echo; echo "🎉 Done. Reload the viewer: a فا button shows on Claude's replies (key F = translate all)."
    exit 0; }
  sleep 0.5
done
printf '  \033[31m✘\033[0m The translator did not answer. Last log lines:\n'; tail -n 15 "$LOG" 2>/dev/null | sed 's/^/  /'; exit 1
