r"""Referensi NER Python untuk cek silang `opini bench ner` (M3).

Menjalankan pipeline Hugging Face `token-classification` (aggregation_strategy="first") dengan bobot
PyTorch `cahya/bert-base-indonesian-NER` pada revisi yang dipin, atas 20 kalimat Indonesia, lalu menulis
JSON yang disematkan ke `internal/bench/nerref/reference.json`. Go (hugot/ORT + agregasi
`nlp.AggregateFirst`) dibandingkan dengan angka ini: id token, tipe + rentang karakter entitas, skor.

Selain itu skrip memverifikasi bahwa `tokenizer.json` hasil ekspor (fast tokenizer) menghasilkan id token
yang sama dengan `BertTokenizer` lambat dari `vocab.txt` asli.

Jalankan (Windows, semua cache di E:):
    $env:HF_HOME='E:\hf'; $env:UV_CACHE_DIR='E:\uv\cache'
    uv run --no-project --python 3.12 --with torch --with transformers `
        python -I ml/ner_reference.py --onnx-dir E:\opini-data\models\onnx\indonesian-ner `
        --out internal/bench/nerref/reference.json
"""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

MODEL = "cahya/bert-base-indonesian-NER"
REVISION = "a3a3fa494cf7555ef87f446af5e826de3ed181c0"

# Kalimat ditulis sendiri untuk uji (bukan kutipan berita).
SENTENCES = [
    "Presiden Joko Widodo meresmikan Bendungan Sadawarna di Subang, Jawa Barat, pada Selasa pagi.",
    "Menteri Keuangan Sri Mulyani mengatakan kenaikan PPN menjadi 12 persen berlaku mulai Januari.",
    "Polda Metro Jaya menahan dua tersangka kasus penipuan investasi bodong di Jakarta Selatan.",
    "Anies Baswedan dan Ganjar Pranowo hadir dalam debat yang digelar KPU di Istora Senayan.",
    "Banjir merendam ratusan rumah warga di Kabupaten Bandung setelah Sungai Citarum meluap.",
    "Bank Indonesia mempertahankan suku bunga acuan sebesar 6 persen dalam rapat dewan gubernur.",
    "Pemain Timnas Indonesia, Marselino Ferdinan, mencetak gol ke gawang Vietnam di Stadion GBK.",
    "KPK memeriksa mantan Gubernur Papua Lukas Enembe terkait dugaan suap proyek infrastruktur.",
    "Warga Surabaya mengeluhkan antrean panjang di kantor BPJS Kesehatan sejak pagi hari.",
    "Gojek dan Tokopedia resmi bergabung membentuk GoTo pada Mei 2021.",
    "Undang-Undang Cipta Kerja kembali digugat buruh ke Mahkamah Konstitusi.",
    "Prabowo Subianto bertemu Perdana Menteri Malaysia Anwar Ibrahim di Kuala Lumpur.",
    "Harga cabai rawit di Pasar Induk Kramat Jati naik menjadi Rp80.000 per kilogram.",
    "Universitas Gadjah Mada membuka pendaftaran beasiswa untuk mahasiswa asal Nusa Tenggara Timur.",
    "Gunung Merapi kembali mengeluarkan awan panas guguran ke arah Kali Bebeng.",
    "Ridwan Kamil meninjau pembangunan Masjid Al Jabbar bersama pejabat Pemprov Jawa Barat.",
    "PT Pertamina menaikkan harga Pertamax di seluruh SPBU mulai hari ini.",
    "Ribuan umat Muslim melaksanakan salat Idul Fitri di Masjid Istiqlal, Jakarta Pusat.",
    "Kapolri Jenderal Listyo Sigit Prabowo memimpin apel pengamanan Natal di Monas.",
    "Kementerian Kesehatan mencatat lonjakan kasus demam berdarah di Bali dan Lombok.",
]


def main() -> int:
    sys.stdout.reconfigure(encoding="utf-8")
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", required=True)
    ap.add_argument("--onnx-dir", required=True, help="folder ekspor ONNX (tokenizer.json)")
    a = ap.parse_args()

    import torch  # impor lambat: berat
    import transformers
    from transformers import (AutoModelForTokenClassification, BertTokenizer,
                              PreTrainedTokenizerFast, pipeline)

    fast = PreTrainedTokenizerFast(tokenizer_file=str(Path(a.onnx_dir) / "tokenizer.json"))
    slow = BertTokenizer.from_pretrained(MODEL, revision=REVISION)
    for s in SENTENCES:
        f_ids = fast(s)["input_ids"]
        s_ids = slow(s)["input_ids"]
        if f_ids != s_ids:
            print(f"GAGAL: id tokenizer.json != vocab.txt untuk {s!r}\n{f_ids}\n{s_ids}", file=sys.stderr)
            return 1

    from transformers import AutoTokenizer
    tok = AutoTokenizer.from_pretrained(MODEL, revision=REVISION)
    model = AutoModelForTokenClassification.from_pretrained(MODEL, revision=REVISION)
    model.eval()
    ner = pipeline("token-classification", model=model, tokenizer=tok, aggregation_strategy="first")

    cases = []
    with torch.no_grad():
        for s in SENTENCES:
            enc = tok(s)
            ents = ner(s)
            cases.append({
                "text": s,
                "input_ids": enc["input_ids"],
                "entities": [
                    {
                        "type": e["entity_group"],
                        "start": int(e["start"]),  # offset KARAKTER
                        "end": int(e["end"]),
                        "text": s[int(e["start"]):int(e["end"])],
                        "score": round(float(e["score"]), 6),
                    }
                    for e in ents
                ],
            })
    out = {
        "model": MODEL,
        "revision": REVISION,
        "aggregation": "first",
        "transformers": transformers.__version__,
        "torch": torch.__version__,
        "tokenizer_fast_equals_vocab": True,
        "cases": cases,
    }
    p = Path(a.out)
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(json.dumps(out, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
    n = sum(len(c["entities"]) for c in cases)
    print(f"OK: {len(cases)} kalimat, {n} entitas → {p}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
