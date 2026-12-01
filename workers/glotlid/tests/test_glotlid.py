"""Uji worker GlotLID: kontrak JSONL dengan model palsu, dan (opsional) model asli bila GLOTLID_MODEL di-set."""

from __future__ import annotations

import json
import os
import subprocess
import sys
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import glotlid_worker as w  # noqa: E402


class FakeModel:
    def __init__(self):
        self.seen = []

    def predict(self, text, k=1):
        self.seen.append(text)
        return (["__label__ind_Latn", "__label__zsm_Latn", "__label__jav_Latn"][:k], [0.9, 0.07, 0.03][:k])


def test_clean_buang_baris_baru_dan_potong():
    assert w.clean("a\nb\r\nc d") == "a b c d"
    assert len(w.clean("x" * 5000)) == w.MAX_CHARS


def test_handle_line_label_tanpa_prefiks_dan_urut():
    m = FakeModel()
    out = w.handle_line(m, json.dumps({"id": 7, "text": "Saya\nsuka"}), 2)
    assert out == {"id": 7, "labels": [{"label": "ind_Latn", "score": 0.9}, {"label": "zsm_Latn", "score": 0.07}]}
    assert m.seen == ["Saya suka"]


def test_handle_line_teks_kosong_dan_rusak():
    m = FakeModel()
    assert w.handle_line(m, json.dumps({"id": 1, "text": "   "}), 3) == {"id": 1, "labels": []}
    assert w.handle_line(m, "{bukan json", 3)["error"].startswith("json tidak valid")
    assert w.handle_line(m, json.dumps({"text": "x"}), 3)["error"] == "baris tanpa id bilangan bulat"
    assert w.handle_line(m, json.dumps({"id": 2, "text": 5}), 3) == {"id": 2, "error": "text bukan string"}
    assert m.seen == []


MODEL = os.environ.get("GLOTLID_MODEL", "")


@pytest.mark.skipif(not MODEL or not Path(MODEL).exists(), reason="GLOTLID_MODEL tidak di-set")
def test_model_asli_lewat_proses():
    lines = [
        {"id": 1, "text": "Pemerintah akhirnya menurunkan harga BBM setelah protes mahasiswa di berbagai kota."},
        {"id": 2, "text": "Aku ora ngerti kenapa reregan beras saiki mundhak terus, wong cilik tambah susah."},
        {"id": 3, "text": "Abdi teu terang naon sababna harga beas naek wae, kumaha atuh ieu teh."},
        {"id": 4, "text": "The government finally lowered fuel prices after student protests."},
    ]
    inp = "".join(json.dumps(x) + "\n" for x in lines)
    p = subprocess.run(
        [sys.executable, "-I", str(Path(w.__file__)), "--model", MODEL],
        input=inp.encode("utf-8"), capture_output=True, timeout=120, check=True,
    )
    out = [json.loads(x) for x in p.stdout.decode("utf-8").splitlines()]
    assert out[0]["type"] == "ready"
    top = {o["id"]: o["labels"][0]["label"] for o in out[1:]}
    assert top == {1: "ind_Latn", 2: "jav_Latn", 3: "sun_Latn", 4: "eng_Latn"}
