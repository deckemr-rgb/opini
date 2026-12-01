"""Validasi statis + uji lokal kecil untuk ml/finetune_multihead.ipynb (tanpa GPU, tanpa torch).

1. nbformat.validate dan setiap sel kode lolos ast.parse (baris magic %/! dibuang).
2. Tag wajib ada: `lokal` (praproses/tokenisasi) dan `gpu` (latih/ekspor/verifikasi).
3. Sel bertag `lokal` dijalankan berurutan pada SAMPEL (default 50) baris per split, CPU, data IndoNLU
   dari --data (sudah diunduh, sha256 dicek oleh sel notebook).
4. normalize_tweet notebook == kasus bersama ml/testdata/normalize_cases.json (dipakai juga test Go).
5. periksa_folder (sel verifikasi notebook) menerima fixture Go testdata/multihead/indobertweet-multihead
   dan menolak varian rusak: aturan Python dan nlp.DetectMultihead konsisten.

Jalankan (semua cache di E:):
    $env:HF_HOME='E:\\hf'; $env:UV_CACHE_DIR='E:\\uv\\cache'
    uv run --no-project --python 3.12 --with nbformat==5.11.1 --with pandas==3.1.2 `
        --with transformers==5.25.0 --with tokenizers==0.23.3 python -I ml/check_notebook.py `
        --data E:\\opini-data\\tmp\\m3-finetune\\data
"""

from __future__ import annotations

import argparse
import ast
import contextlib
import copy
import io
import json
import os
import shutil
import sys
import tempfile
from pathlib import Path

ML = Path(__file__).resolve().parent
REPO = ML.parent


def sumber(cell) -> str:
    # baris magic IPython (%pip, !ls) bukan Python
    return "\n".join(l for l in cell.source.splitlines() if not l.lstrip().startswith(("%", "!")))


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--nb", default=str(ML / "finetune_multihead.ipynb"))
    ap.add_argument("--data", required=True, help="folder berisi berkas IndoNLU (nama rel dengan '/' -> '_')")
    ap.add_argument("--sampel", type=int, default=50)
    a = ap.parse_args()

    import nbformat

    nb = nbformat.read(a.nb, as_version=4)
    nbformat.validate(nb)
    kode = [c for c in nb.cells if c.cell_type == "code"]
    for i, c in enumerate(kode):
        ast.parse(sumber(c), filename="sel-%d" % i)
        if c.get("outputs") or c.get("execution_count"):
            raise SystemExit("sel %d berisi keluaran tersimpan: bersihkan sebelum commit" % i)
    tags = {t for c in kode for t in c.metadata.get("tags", [])}
    for t in ("lokal", "gpu", "kaggle"):
        if t not in tags:
            raise SystemExit("tag sel %r tidak ada" % t)
    semua = "\n".join(c.source for c in kode)
    for wajib in ('"opini-multihead/1"', '"opini/indobertweet-multihead"', '"indobertweet-v1"', 'output_names=["logits"]',
                  "tokenizer.json", "heads.json", "config.json", "classification_report"):
        if wajib not in semua:
            raise SystemExit("notebook tidak memuat %s" % wajib)
    print("statis OK: %d sel (%d kode), tag %s" % (len(nb.cells), len(kode), sorted(tags)))

    out = tempfile.mkdtemp(prefix="nb-lokal-", dir=os.environ.get("OPINI_NB_TMP"))
    os.environ.update(OPINI_NB_LOKAL="1", OPINI_NB_DATA=a.data, OPINI_NB_SAMPEL=str(a.sampel), OPINI_NB_OUT=out)
    ns: dict = {"__name__": "__nb__"}
    try:
        for i, c in enumerate(kode):
            if "lokal" not in c.metadata.get("tags", []):
                continue
            buf = io.StringIO()
            with contextlib.redirect_stdout(buf):
                exec(compile(sumber(c), "sel-%d" % i, "exec"), ns)
            print("-- sel %d (lokal) --\n%s" % (i, buf.getvalue().rstrip()))

        # 3. ukuran sampel & tokenisasi
        for task, parts in ns["DATA"].items():
            for split, df in parts.items():
                assert len(df) == a.sampel, (task, split, len(df))
                assert len(ns["ENC"][task][split]["input_ids"]) == a.sampel
        # 4. normalisasi = kasus bersama Go
        kasus = json.loads((ML / "testdata" / "normalize_cases.json").read_text(encoding="utf-8"))
        for k in kasus:
            got = ns["normalize_tweet"](k["in"])
            assert got == k["out"], ("normalize_tweet", k, got)
        assert [(k["in"], k["out"]) for k in kasus] == list(ns["KASUS_NORMALISASI"]), "KASUS_NORMALISASI notebook != normalize_cases.json"
        print("normalisasi OK: %d kasus bersama Go" % len(kasus))

        # 5. periksa_folder (sel verifikasi) vs fixture Go
        sel_v = next(c for c in kode if "def periksa_folder" in c.source)
        fn = next(n for n in ast.parse(sumber(sel_v)).body if isinstance(n, ast.FunctionDef) and n.name == "periksa_folder")
        exec(compile(ast.Module(body=[fn], type_ignores=[]), "periksa_folder", "exec"), ns)
        fixture = REPO / "testdata" / "multihead" / "indobertweet-multihead"
        spec = ns["periksa_folder"](fixture)
        assert [h["task"] for h in spec["heads"]] == [h["task"] for h in ns["HEADS"]], "urutan head fixture != notebook"
        assert spec["heads"] == ns["HEADS"], "label head fixture != notebook"
        rusak = Path(out) / "rusak"
        shutil.copytree(fixture, rusak)
        cfg = json.loads((rusak / "config.json").read_text(encoding="utf-8"))
        cfg2 = copy.deepcopy(cfg)
        cfg2["id2label"]["0"], cfg2["id2label"]["1"] = cfg["id2label"]["1"], cfg["id2label"]["0"]
        (rusak / "config.json").write_text(json.dumps(cfg2), encoding="utf-8")
        try:
            ns["periksa_folder"](rusak)
        except AssertionError:
            pass
        else:
            raise SystemExit("periksa_folder menerima id2label tertukar")
        print("periksa_folder OK: fixture Go diterima, id2label tertukar ditolak")
    finally:
        shutil.rmtree(out, ignore_errors=True)
    print("SEMUA OK")
    return 0


if __name__ == "__main__":
    sys.exit(main())
