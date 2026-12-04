# Offline Farsi translator (optional)

Shows Claude's English replies in Farsi, inside the viewer. Translation runs on your own machine
with an open-source model ([quickmt en-fa](https://huggingface.co/quickmt/quickmt-en-fa), CC-BY-4.0,
on [CTranslate2](https://github.com/OpenNMT/CTranslate2)). The model is downloaded once (~400 MB, checked
against its SHA-256); after that nothing leaves your machine — no API, no account.

Why this model: on the FLORES-200 English→Persian test it scores chrF 54.1 / BLEU 26.2, against
49.6 / 20.6 for NLLB-200 600M, and it is about 20× faster. It also translated Claude-style replies more
accurately than the Argos model used before. Contractions (*haven't*, *you'd*) are spelled out first:
with them, the model answers in spoken Persian. Git's *push* is read as *upload*. An older Argos model
folder (`models/translate-en_fa-1_5`) still works: set `FA_TRANSLATOR_MODEL` to its path.

## Install

```bash
translator/install.sh              # install or update (re-run after editing the code)
translator/install.sh --uninstall  # stop and remove the service, keep the model
translator/install.sh --purge      # also delete the model, venv and cache
```

It needs Python 3.9+. It creates a venv and downloads the model into `~/.claude/claude-perfect-ui/translator/`,
then runs the service on `127.0.0.1:8789` (launchd on macOS, `systemd --user` on Linux).

## Use

- **فا** button on each English reply: show / hide its Farsi translation.
- **Settings → Translate replies to Farsi**, or key **F**: translate every reply automatically.
  Only replies near the screen are translated; results are cached in memory and on disk.

Without the service running, the viewer works as before; the button just says the translator is not running.

## What is translated

Only prose. Code blocks, inline code, paths, URLs, flags and identifiers are kept as they are, and the
markdown structure (headings, lists, quotes, tables, bold lead-ins) is preserved. Output gets Persian
half-spaces (می‌شود، تست‌ها) and punctuation (؟ ، ؛).

## Better Persian

The model's output is cleaned up with the mechanical rules of good Persian writing
(`fa_translator/persian.py`):

- translated-smell diction: «می‌باشد» → «است»، «نمودن/می‌نماید» → «کردن/می‌کند»، «جهت» → «برای»;
  filler such as «بدون شک»، «قابل ذکر است» is dropped
- half-spaces: نصب‌کننده، به‌روزرسانی، پس‌زمینه، کرده‌اند، سریع‌تر، تست‌ها، می‌شود
- Persian numerals and percent (۷۲٪، ۰٫۲) in prose, Persian quotes «…», no space before punctuation

Tech words the model gets wrong (*hooks* → «قلاب‌ها», *commit* → «تعهد», *backend* → «عقب‌نشینی») are taken out
before translation and written the way Iranian developers say them, from **`translator/glossary.tsv`**
(`english<TAB>persian`, one per line; edit it and restart the service). Keep it to nouns the model gets
wrong: each entry hides its context from the model, and verbs break the sentence around them.

## API

```
GET  /health                       -> {"ok": true, "model": "quickmt-en-fa", "version": "1.2.0"}
POST /translate {"texts": [md, …]} -> {"texts": [md, …], "ms": 12}
```

Bound to 127.0.0.1 only; requests from origins other than the viewer (`RTL_VIEWER_PORT`, default 8787) are refused.
Settings by environment: `FA_TRANSLATOR_PORT`, `FA_TRANSLATOR_HOME`, `FA_TRANSLATOR_MODEL`,
`FA_TRANSLATOR_THREADS`, `FA_TRANSLATOR_BEAM`, `FA_TRANSLATOR_ORIGINS`. The page reads another
service URL from `localStorage['faview-tr-url']`.

## Layout

```
translator/
  install.sh          service install / update / uninstall
  requirements.txt    pinned ctranslate2 + sentencepiece
  fa_translator/
    config.py         settings from the environment
    engine.py         model wrapper (batched, sentence LRU)
    markdown.py       markdown-aware segmentation, protected spans, restore
    persian.py        half-spaces, letters, punctuation
    cache.py          SQLite cache of finished translations
    server.py         HTTP API + CORS
  tests/              python -m unittest discover -s tests -t .
```
