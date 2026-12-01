"""Referensi embedding Python untuk sanity check `opini bench embed` (M0b(2)).

Menghitung embedding `intfloat/multilingual-e5-small` dengan transformers + torch (mean pooling
atas attention mask + normalisasi L2, persis contoh di model card), lalu menulis JSON yang
disematkan ke `internal/bench/e5ref/reference.json`. Go membandingkan embedding hugot/ORT
dengan angka ini (selisih cosine < 1e-3).

Jalankan (Windows, semua cache di E:):
    $env:HF_HOME='E:\\hf'; $env:UV_CACHE_DIR='E:\\uv\\cache'
    uv run --no-project --python 3.12 --with torch --with transformers --with sentencepiece `
        python -I ml/e5_reference.py --out internal/bench/e5ref/reference.json
"""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

MODEL = "intfloat/multilingual-e5-small"
# Revisi HF yang dipin (sama dengan folder onnx/ yang diunduh, lihat docs/VERSIONS.md).
REVISION = "614241f622f53c4eeff9890bdc4f31cfecc418b3"

# Teks referensi SUDAH memakai prefiks e5 ("query: " / "passage: ").
TEXTS = [
    "query: banjir di Jakarta",
    "passage: Hujan deras sejak semalam membuat sejumlah ruas jalan di Jakarta Timur tergenang hingga 50 sentimeter.",
    "passage: Harga beras di pasar tradisional naik menjelang akhir tahun karena pasokan dari petani berkurang.",
]


def main() -> int:
    sys.stdout.reconfigure(encoding="utf-8")
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", required=True)
    a = ap.parse_args()

    import torch  # impor lambat: berat
    import torch.nn.functional as F
    import transformers
    from transformers import AutoModel, AutoTokenizer

    tok = AutoTokenizer.from_pretrained(MODEL, revision=REVISION)
    model = AutoModel.from_pretrained(MODEL, revision=REVISION)
    model.eval()
    batch = tok(TEXTS, max_length=512, padding=True, truncation=True, return_tensors="pt")
    with torch.no_grad():
        out = model(**batch)
    hidden = out.last_hidden_state.masked_fill(~batch["attention_mask"][..., None].bool(), 0.0)
    emb = hidden.sum(dim=1) / batch["attention_mask"].sum(dim=1)[..., None]
    emb = F.normalize(emb, p=2, dim=1)
    cos = (emb @ emb.T).tolist()

    doc = {
        "model": MODEL,
        "revision": REVISION,
        "generator": f"transformers {transformers.__version__} + torch {torch.__version__} (CPU, fp32), mean pooling + L2",
        "texts": TEXTS,
        "embeddings": [[round(float(x), 7) for x in row] for row in emb.tolist()],
    }
    p = Path(a.out)
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(json.dumps(doc, ensure_ascii=False, indent=1) + "\n", encoding="utf-8", newline="\n")
    print(f"ditulis {p} dim={emb.shape[1]}")
    for i in range(len(TEXTS)):
        print("cos", i, [round(c, 5) for c in cos[i]])
    return 0


if __name__ == "__main__":
    sys.exit(main())
