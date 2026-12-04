"""Tech words written the way Iranian developers say them (translator/glossary.tsv).

The model translates these literally ("hooks" -> «قلاب‌ها», fishing hooks), so they are taken
out before translation like code, and put back as the Persian word from the glossary.
"""
from __future__ import annotations

import os
import re
from pathlib import Path

GLOSSARY_FILE = Path(os.environ.get("FA_TRANSLATOR_GLOSSARY", Path(__file__).resolve().parent.parent / "glossary.tsv"))


def load(path: Path = GLOSSARY_FILE) -> dict[str, str]:
    terms: dict[str, str] = {}
    try:
        lines = path.read_text(encoding="utf-8").splitlines()
    except OSError:
        return terms
    for line in lines:
        if not line.strip() or line.lstrip().startswith("#") or "\t" not in line:
            continue
        en, fa = line.split("\t", 1)
        if en.strip() and fa.strip():
            terms[en.strip().lower()] = fa.strip()
    return terms


def pattern(terms: dict[str, str]) -> re.Pattern[str] | None:
    if not terms:
        return None
    alts = sorted(terms, key=len, reverse=True)       # longest first: "pull request" before "pull"
    return re.compile(r"(?<![\w-])(" + "|".join(re.escape(t).replace(r"\ ", r"\s+") for t in alts) + r")(?![\w-])", re.I)


TERMS = load()
PATTERN = pattern(TERMS)


def lookup(word: str) -> str:
    return TERMS.get(re.sub(r"\s+", " ", word.lower()), word)
