"""English clean-up before translation.

Contractions (haven't, you'd, it's) push the models into spoken Persian (اگه بخوای، نکردم);
spelled out, they answer in written Persian. Only unambiguous forms are expanded.
"""
from __future__ import annotations

import re

_RULES: tuple[tuple[re.Pattern[str], str], ...] = tuple((re.compile(a, re.I), b) for a, b in (
    (r"\bcan['’]t\b", "cannot"),
    (r"\bwon['’]t\b", "will not"),
    (r"\bshan['’]t\b", "shall not"),
    (r"\b(\w+)n['’]t\b", r"\1 not"),
    (r"\bI['’]m\b", "I am"),
    (r"\b(\w+)['’]re\b", r"\1 are"),
    (r"\b(\w+)['’]ve\b", r"\1 have"),
    (r"\b(\w+)['’]ll\b", r"\1 will"),
    (r"\b(I|you|we|they|he|she|it|that|there)['’]d\b", r"\1 would"),
    (r"\b(it|that|there|what|here|where|who|how)['’]s\b", r"\1 is"),
    (r"\blet['’]s\b", "let us"),
))


# git "push" read literally gives «هل دادن», «تحت فشار»; "upload" comes out right. Only in git-like use:
# push it/them/this/that/these/those, push (the/your/my) branch/changes/commits/fix/tag, push to, pushed.
_PUSH_RE = re.compile(
    r"\b([Pp])ush(ed|es|ing)?\b"
    r"(?=(?:\s+(?:it|them|this|that|these|those|to)\b)"
    r"|(?:\s+(?:the|your|my|our)?\s*(?:branch(?:es)?|changes|commits?|fix(?:es)?|tags?)\b)"
    r"|\s*[.,;:!?)]|\s*$)")
_PUSH = {"": "upload", "ed": "uploaded", "es": "uploads", "ing": "uploading"}


def rewrite_dev_words(text: str) -> str:
    def push(m: re.Match[str]) -> str:
        w = _PUSH[m.group(2) or ""]
        return w.capitalize() if m.group(1) == "P" else w
    return _PUSH_RE.sub(push, text)


def prepare(text: str) -> str:
    """Everything done to an English sentence before the model sees it."""
    return rewrite_dev_words(expand_contractions(text))


def expand_contractions(text: str) -> str:
    for pat, rep in _RULES:
        text = pat.sub(rep, text)
    return text
