"""Worker batch GlotLID untuk `opini lang glotlid` (M3, KONSEP §7 langkah 6).

Kontrak JSONL (UTF-8, satu objek per baris; lihat internal/lang/glotlid.go):

stdin  : {"id": <int>, "text": "<teks>"}            satu baris per post
stdout : baris pertama {"type": "ready", "model": "<nama berkas>", "labels": <jumlah label>}
         lalu satu baris per input, URUTAN SAMA dengan input:
         {"id": <int>, "labels": [{"label": "ind_Latn", "score": 0.98}, ...]}   (top-k, skor menurun)
         {"id": <int>, "error": "<pesan>"}                                       (baris input rusak)
stderr : log bebas (tidak pernah berisi teks post).
exit   : 0 = stdin habis dan semua baris terjawab; 2 = argumen/model salah.

Model: cis-lmu/glotlid (Apache-2.0 plus notices), berkas `model_v4.ftz` (kuantisasi v4, 101 MB; label
teratas sama dengan v4 penuh untuk 99,8% baris menurut model card). Revisi & sha256 dipin di
docs/VERSIONS.md dan diperiksa Go sebelum worker dijalankan.

Jalankan (dipanggil Go, bukan manual):
    uv run --project workers/glotlid --frozen --no-dev python -I workers/glotlid/glotlid_worker.py --model <path>
"""

from __future__ import annotations

import argparse
import json
import sys

# Batas panjang teks yang diprediksi (karakter). GlotLID v4 dilatih pada potongan pendek; teks panjang
# hanya memperlambat tanpa menambah akurasi.
MAX_CHARS = 2000


def clean(text: str) -> str:
    """fastText menolak '\\n' dalam teks prediksi: ganti semua pemisah baris dengan spasi."""
    text = text.replace("\r", " ").replace("\n", " ").replace(" ", " ").replace(" ", " ")
    return " ".join(text.split())[:MAX_CHARS]


def strip_label(label: str) -> str:
    return label[len("__label__"):] if label.startswith("__label__") else label


def handle_line(model, line: str, k: int) -> dict:
    try:
        obj = json.loads(line)
    except json.JSONDecodeError as e:
        return {"id": None, "error": f"json tidak valid: {e.msg}"}
    if not isinstance(obj, dict) or not isinstance(obj.get("id"), int):
        return {"id": None, "error": "baris tanpa id bilangan bulat"}
    pid = obj["id"]
    text = obj.get("text")
    if not isinstance(text, str):
        return {"id": pid, "error": "text bukan string"}
    text = clean(text)
    if not text:
        return {"id": pid, "labels": []}
    labels, scores = model.predict(text, k=k)
    out = [{"label": strip_label(l), "score": round(float(s), 6)} for l, s in zip(labels, scores)]
    return {"id": pid, "labels": out}


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--model", required=True, help="path model_v4.ftz / model.bin GlotLID")
    ap.add_argument("--k", type=int, default=3, help="jumlah label teratas per teks")
    args = ap.parse_args(argv)
    if args.k < 1 or args.k > 10:
        print("glotlid: --k harus 1..10", file=sys.stderr)
        return 2

    sys.stdin.reconfigure(encoding="utf-8", errors="replace")
    sys.stdout.reconfigure(encoding="utf-8", line_buffering=True)

    import fasttext  # paket fasttext-turbo (drop-in, modul tetap bernama fasttext)

    try:
        model = fasttext.load_model(args.model)
    except Exception as e:  # noqa: BLE001 — pesan dikembalikan ke Go lewat stderr + exit 2
        print(f"glotlid: gagal memuat model {args.model}: {e}", file=sys.stderr)
        return 2
    name = args.model.replace("\\", "/").rsplit("/", 1)[-1]
    print(json.dumps({"type": "ready", "model": name, "labels": len(model.get_labels())}), flush=True)

    n = 0
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        sys.stdout.write(json.dumps(handle_line(model, line, args.k), ensure_ascii=False) + "\n")
        sys.stdout.flush()
        n += 1
    print(f"glotlid: selesai, {n} baris", file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
