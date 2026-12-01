r"""Ekspor model HF (text-/token-classification) ke ONNX untuk opini-gpu (hugot).

NER (M3):
    ... ml/export_onnx.py --task token-classification --model cahya/bert-base-indonesian-NER `
        --revision a3a3fa494cf7555ef87f446af5e826de3ed181c0 --out E:\opini-data\models\onnx\indonesian-ner
Bila optimum tidak menulis tokenizer.json, bangun dengan ml/ner_tokenizer.py.

Jalankan (Windows, semua cache di E:):
    $env:HF_HOME='E:\hf'; $env:UV_CACHE_DIR='E:\uv\cache'
    uv run --no-project --python 3.12 --with optimum-onnx --with torch --with onnxruntime `
        ml/export_onnx.py --model w11wo/indonesian-roberta-base-sentiment-classifier `
        --out E:\opini-data\models\onnx\indonesian-roberta-sentiment

Catatan: optimum >= 2.x memindahkan eksportir ONNX ke paket `optimum-onnx`
(extra `optimum[exporters]` sudah tidak ada). Setara CLI:
    optimum-cli export onnx --model <id> --task text-classification <out>
"""

from __future__ import annotations

import argparse
import hashlib
import json
import sys
from pathlib import Path


def sha256(p: Path) -> str:
    h = hashlib.sha256()
    with p.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--model", required=True)
    ap.add_argument("--revision", default="main")
    ap.add_argument("--out", required=True)
    ap.add_argument("--task", default="text-classification",
                    help="task optimum: text-classification | token-classification")
    a = ap.parse_args()

    from optimum.exporters.onnx import main_export  # impor lambat: berat

    out = Path(a.out)
    main_export(a.model, output=out, task=a.task, revision=a.revision)
    for need in ("model.onnx", "config.json"):
        if not (out / need).exists():
            print(f"GAGAL: {need} tidak ada di {out}", file=sys.stderr)
            return 1
    if not (out / "tokenizer.json").exists():
        print(f"PERINGATAN: tokenizer.json tidak ada di {out}; jalankan ml/ner_tokenizer.py", file=sys.stderr)
    meta = {
        "model": a.model,
        "revision": a.revision,
        "task": a.task,
        "files": {p.name: sha256(p) for p in sorted(out.iterdir()) if p.is_file()},
    }
    print(json.dumps(meta, indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main())
