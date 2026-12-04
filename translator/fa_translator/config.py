"""Settings, read once from the environment (all optional)."""
from __future__ import annotations

import os
from dataclasses import dataclass, field
from pathlib import Path

RUNTIME = Path(os.environ.get("FA_TRANSLATOR_HOME", Path.home() / ".claude" / "claude-perfect-ui" / "translator"))


def _origins() -> tuple[str, ...]:
    raw = os.environ.get("FA_TRANSLATOR_ORIGINS", "")
    if raw:
        return tuple(o.strip().rstrip("/") for o in raw.split(",") if o.strip())
    port = os.environ.get("RTL_VIEWER_PORT", "8787")
    return (f"http://127.0.0.1:{port}", f"http://localhost:{port}")


# best first: quickmt en-fa (FLORES-200 en->fa chrF 54.1, vs NLLB-600M 49.6), then the older Argos model
MODELS = ("quickmt-en-fa", "translate-en_fa-1_5")


def _model_dir() -> Path:
    if os.environ.get("FA_TRANSLATOR_MODEL"):
        return Path(os.environ["FA_TRANSLATOR_MODEL"])
    for name in MODELS:
        d = RUNTIME / "models" / name
        if d.is_dir() and any((d / f).is_file() for f in ("model.bin", "model/model.bin")):
            return d
    return RUNTIME / "models" / MODELS[0]


@dataclass(frozen=True)
class Config:
    host: str = "127.0.0.1"   # local only, never 0.0.0.0
    port: int = int(os.environ.get("FA_TRANSLATOR_PORT", "8789"))
    model_dir: Path = field(default_factory=lambda: _model_dir())
    cache_db: Path = RUNTIME / "cache.sqlite3"
    threads: int = int(os.environ.get("FA_TRANSLATOR_THREADS", "4"))
    beam_size: int = int(os.environ.get("FA_TRANSLATOR_BEAM", "2"))
    max_texts: int = 32           # texts per request
    max_chars: int = 40_000       # chars per text
    max_body: int = 1_000_000     # bytes per request
    origins: tuple[str, ...] = field(default_factory=_origins)
