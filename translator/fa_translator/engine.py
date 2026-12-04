"""The translation model: CTranslate2 + SentencePiece, loaded once, batched calls.

Three model layouts are supported; the folder's files say which one it is:

* Argos Translate package  model/model.bin + sentencepiece.model (+ metadata.json)
* quickmt                  model.bin + src.spm.model + tgt.spm.model
* NLLB-200 (CTranslate2)   model.bin + sentencepiece.bpe.model, language tags eng_Latn -> pes_Arab
"""
from __future__ import annotations

import json
import threading
from collections import OrderedDict
from dataclasses import dataclass
from pathlib import Path
from typing import Callable, Sequence

from .english import prepare

NLLB_SRC, NLLB_TGT = "eng_Latn", "pes_Arab"


@dataclass(frozen=True)
class Layout:
    kind: str                      # argos | quickmt | nllb
    model: Path                    # folder with model.bin
    src_spm: Path
    tgt_spm: Path
    model_id: str


def detect(model_dir: Path) -> Layout:
    """Which kind of model is in model_dir (FileNotFoundError when none)."""
    d = model_dir
    if (d / "model" / "model.bin").is_file() and (d / "sentencepiece.model").is_file():
        info = json.loads((d / "metadata.json").read_text()) if (d / "metadata.json").is_file() else {}
        mid = f"{info.get('from_code', 'en')}-{info.get('to_code', 'fa')}-{info.get('package_version', '?')}"
        return Layout("argos", d / "model", d / "sentencepiece.model", d / "sentencepiece.model", mid)
    if (d / "model.bin").is_file() and (d / "src.spm.model").is_file() and (d / "tgt.spm.model").is_file():
        return Layout("quickmt", d, d / "src.spm.model", d / "tgt.spm.model", d.name)
    if (d / "model.bin").is_file() and (d / "sentencepiece.bpe.model").is_file():
        return Layout("nllb", d, d / "sentencepiece.bpe.model", d / "sentencepiece.bpe.model", "nllb-" + d.name)
    raise FileNotFoundError(f"no model found in {model_dir} (run translator/install.sh)")


class Engine:
    """Sentence-level translator with an in-memory LRU of recent sentences."""

    def __init__(self, model_dir: Path, threads: int = 4, beam_size: int = 2, lru_size: int = 20_000) -> None:
        import ctranslate2            # imported here so tests can run without the model
        import sentencepiece

        self.layout = detect(model_dir)
        self._tr = ctranslate2.Translator(str(self.layout.model), device="cpu", compute_type="int8",
                                          inter_threads=1, intra_threads=threads)
        self._src = sentencepiece.SentencePieceProcessor(model_file=str(self.layout.src_spm))
        self._tgt = (self._src if self.layout.tgt_spm == self.layout.src_spm
                     else sentencepiece.SentencePieceProcessor(model_file=str(self.layout.tgt_spm)))
        self._beam = beam_size
        self._lock = threading.Lock()   # one batch at a time; each batch already uses all threads
        self._lru: OrderedDict[str, str] = OrderedDict()
        self._lru_size = lru_size
        self._encode, self._decode, self._prefix = self._codec()

    @property
    def model_id(self) -> str:
        return self.layout.model_id

    def _codec(self) -> tuple[Callable[[str], list[str]], Callable[[list[str]], str], list[str] | None]:
        enc = lambda s: self._src.encode(s, out_type=str)  # noqa: E731
        if self.layout.kind == "nllb":
            # language tags around the source; the target starts with its language tag, dropped on decode
            return (lambda s: [NLLB_SRC] + enc(s) + ["</s>"],
                    lambda toks: self._tgt.decode(toks[1:] if toks[:1] == [NLLB_TGT] else toks),
                    [NLLB_TGT])
        return enc, lambda toks: self._tgt.decode(toks), None

    def translate(self, sentences: Sequence[str]) -> list[str]:
        todo = [s for s in dict.fromkeys(sentences) if s not in self._lru]
        if todo:
            with self._lock:
                tokens = [self._encode(prepare(s)) for s in todo]
                kw = {"target_prefix": [self._prefix] * len(tokens)} if self._prefix else {}
                results = self._tr.translate_batch(tokens, beam_size=self._beam, max_decoding_length=512,
                                                   max_batch_size=32, repetition_penalty=1.1, **kw)
            for src, res in zip(todo, results):
                self._remember(src, self._decode(res.hypotheses[0]).strip())
        out = []
        for s in sentences:
            self._lru.move_to_end(s)
            out.append(self._lru[s])
        return out

    def _remember(self, src: str, dst: str) -> None:
        self._lru[src] = dst
        while len(self._lru) > self._lru_size:
            self._lru.popitem(last=False)
