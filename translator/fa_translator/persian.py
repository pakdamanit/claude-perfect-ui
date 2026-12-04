"""Clean up model output into properly written Persian."""
from __future__ import annotations

import re

ZWNJ = "‌"
_FA = "؀-ۿ"

_PREFIX_MI = re.compile(rf"(^|[\s(«])(ن?می)\s+(?=[{_FA}])")
_SUFFIX_HA = re.compile(rf"(?<=[{_FA}])\s+(ها|های|هایی|هایم|هایت|هایش|هایمان|هایتان|هایشان)(?=$|[\s.,،؛:!؟)»])")
_PUNCT = str.maketrans({"?": "؟", ";": "؛", ",": "،"})
_ARABIC = str.maketrans({"ي": "ی", "ك": "ک", "ى": "ی"})


def is_persian_char(ch: str) -> bool:
    return "؀" <= ch <= "ۿ"


def normalize(text: str) -> str:
    """Half-spaces (می‌رود, کتاب‌ها), Persian letters and punctuation."""
    text = text.translate(_ARABIC)
    text = _PREFIX_MI.sub(lambda m: m.group(1) + m.group(2) + ZWNJ, text)
    text = _SUFFIX_HA.sub(lambda m: ZWNJ + m.group(1), text)
    return text.translate(_PUNCT)


def persian_ratio(text: str) -> float:
    fa = sum(1 for c in text if is_persian_char(c))
    latin = sum(1 for c in text if c.isascii() and c.isalpha())
    return fa / (fa + latin) if fa + latin else 0.0


# ---------- polish: the mechanical rules of the persian-writing guide ----------
# Translated-smell diction (§1), filler (§2), half-spaces, numerals, quotes (§4).
# Runs on model output while code is still a placeholder (X0…), so code is never touched.

_W = rf"[{_FA}{ZWNJ}]"
_DICTION = [(re.compile(p), r) for p, r in (
    (r"نمی‌باشد", "نیست"), (r"نمی‌باشند", "نیستند"), (r"می‌باشند", "هستند"), (r"می‌باشد", "است"),
    (r"نمی‌نماید", "نمی‌کند"), (r"می‌نمایند", "می‌کنند"), (r"می‌نماید", "می‌کند"), (r"می‌نمایید", "می‌کنید"),
    (rf"(?<!{_W})نمایید(?!{_W})", "کنید"), (rf"(?<!{_W})نماید(?!{_W})", "کند"), (rf"(?<!{_W})نمودن(?!{_W})", "کردن"),
    (rf"(?<!{_W})نموده(?!{_W})", "کرده"), (rf"(?<!{_W})نمود(?!{_W})", "کرد"),
    (rf"(?<!در )(?<!به )(?<!{_W})جهت(?!{_W})", "برای"),
    (r"شما می‌توانید که\s*", "می‌توانید "),
    (r"(?:بدون شک|قابل ذکر است(?: که)?|شایان ذکر است(?: که)?|لازم به ذکر است(?: که)?)[،,]?\s*", ""),
)]
_COMPOUNDS = [(re.compile(rf"(?<!{_W}){a}(?!{_W})"), b) for a, b in (
    ("به روز رسانی", "به‌روزرسانی"), ("به روزرسانی", "به‌روزرسانی"), ("به روز", "به‌روز"),
    ("پس زمینه", "پس‌زمینه"), ("پیش فرض", "پیش‌فرض"), ("پیش نمایش", "پیش‌نمایش"), ("پیش نیاز", "پیش‌نیاز"),
    ("به طور", "به‌طور"), ("به عنوان", "به‌عنوان"), ("راه اندازی", "راه‌اندازی"), ("بار گذاری", "بارگذاری"),
    ("نصب کننده", "نصب‌کننده"), ("برنامه ریزی", "برنامه‌ریزی"), ("هم زمان", "هم‌زمان"), ("خود کار", "خودکار"),
)]
_JOIN_SUFFIX = re.compile(rf"(?<=[{_FA}]) (سازی|کننده|کنندگان|گذاری|پذیر|ناپذیر|تر|ترین)(?!{_W})")
_JOIN_AFTER_HE = re.compile(rf"(?<=[{_FA}]ه) (ای|اید|ایم|اند|ام|ات|اش)(?!{_W})")
# past participle glued to its ending (نکردهام -> نکرده‌ام)
_GLUED_AFTER_DE = re.compile(rf"(?<=[{_FA}][دت]ه)(ام|ایم|اید|اند|ای)(?!{_W})")
_DIGITS = str.maketrans("0123456789", "۰۱۲۳۴۵۶۷۸۹")
# a plain number in prose: not part of a word, version, path or placeholder (X12)
_NUMBER = re.compile(r"(?<![\w.\-/:])(\d+(?:\.\d+)?)(%?)(?![\w\-/:]|\.\d)")
_QUOTES = re.compile(r"[\"“]([^\"“”\n]{1,120})[\"”]")


def polish(text: str) -> str:
    for rx, rep in _DICTION:
        text = rx.sub(rep, text)
    for rx, rep in _COMPOUNDS:
        text = rx.sub(rep, text)
    text = _JOIN_SUFFIX.sub(lambda m: ZWNJ + m.group(1), text)
    text = _JOIN_AFTER_HE.sub(lambda m: ZWNJ + m.group(1), text)
    text = _GLUED_AFTER_DE.sub(lambda m: ZWNJ + m.group(1), text)
    text = re.sub(r"(?<!\S)رو(?=\s|$)", "را", text)          # spoken object marker -> written
    text = _NUMBER.sub(lambda m: m.group(1).translate(_DIGITS).replace(".", "٫") + ("٪" if m.group(2) else ""), text)
    text = _QUOTES.sub(r"«\1»", text)
    text = re.sub(r"\s+([:؛،.!؟)»])", r"\1", text)          # no space before punctuation
    return re.sub(r"  +", " ", text).strip()
