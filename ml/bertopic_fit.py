# /// script
# requires-python = ">=3.12,<3.13"
# dependencies = [
#   "bertopic==0.17.4",
#   "umap-learn==0.6.0",
#   "hdbscan==0.8.44",
#   "scikit-learn==1.9.1",
#   "numpy==2.5.5",
# ]
# ///
"""Fit BERTopic untuk Opini (PROMPT M4, KONSEP §7 langkah 8).

Kontrak (KONSEP §5, JSONL UTF-8):

  masukan  (--in, dibuat `opini isu fit`): satu baris per post
    {"post_pk": 123, "text": "teks ternormalisasi", "vec": [384 float]}   # embedding e5 dari M3

  keluaran (--out atau stdout):
    {"type":"meta","seed":42,"sample_n":N,"input_n":M,"params":{...},"versions":{...}}
    {"type":"topic","topic_id":0,"label":"ppn · pajak · naik","keywords":[...],"size":120,
     "centroid":[384 float, L2-normal],"min_similarity":0.71}
    {"type":"assign","post_pk":123,"topic_id":0,"similarity":0.83}      # -1 = outlier
    {"type":"done","topics":K,"outliers":O}

Exit code: 0 selesai · 13 masukan tidak valid (mis. terlalu sedikit post) · lainnya galat.

Embedding TIDAK dihitung di sini: vektor e5 halfvec(384) yang sudah ada dari M3 dipakai ulang
(`embedding_model=None` + `embeddings=`), sehingga centroid berada di ruang yang sama dengan
penugasan centroid di Go (internal/isu) untuk post baru. Centroid = rata-rata vektor e5
ter-normalisasi L2 anggota topik (bukan ruang UMAP), lalu dinormalisasi ulang.

Sampel ≤ 200 ribu (`--sample-max`), diambil deterministik dengan `--seed` (dicatat di meta).
Probabilitas topik tidak dihitung (calculate_probabilities=False, KONSEP §7).

Jalankan (cache di E:):
    $env:UV_CACHE_DIR='E:\\uv\\cache'; $env:UV_PYTHON_INSTALL_DIR='E:\\uv\\python'
    uv run --script ml/bertopic_fit.py --in sampel.jsonl --out hasil.jsonl --seed 42
"""

from __future__ import annotations

import argparse
import json
import math
import random
import sys
from dataclasses import dataclass, field
from typing import Callable, Iterable, Sequence, TextIO

EXIT_INVALID = 13
DIM = 384
DEFAULT_SAMPLE_MAX = 200_000
OUTLIER = -1

# Stopword ringkas id/en (kata fungsi) untuk c-TF-IDF; teks sudah ternormalisasi slang (text_norm).
STOPWORDS = sorted(
    set(
        """
yang dan di ke dari untuk dengan pada ini itu ada tidak juga akan sudah atau saja karena dalam
oleh agar bisa jadi lebih masih belum kalau kami kita saya aku kamu dia mereka anda ia nya pun
lah kah tak ya yg dgn utk tdk aja gak ga nggak enggak udah sih dong deh kok nih tuh mau harus
para bagi sebagai secara telah sangat hanya namun tapi tetapi serta hingga sampai antara setelah
sebelum saat ketika jika bila maka seperti tersebut adalah merupakan banyak semua satu dua tiga
the a an and or of to in on for with is are was were be been it this that at by from as not
https http www com co id amp rt
""".split()
    )
)


@dataclass
class Doc:
    post_pk: int
    text: str
    vec: list[float]


@dataclass
class Topic:
    topic_id: int
    label: str
    keywords: list[str]
    size: int
    centroid: list[float]
    min_similarity: float


@dataclass
class FitResult:
    topics: list[Topic]
    assign: list[tuple[int, int, float]]  # (post_pk, topic_id, similarity)
    params: dict = field(default_factory=dict)
    versions: dict = field(default_factory=dict)


class InputError(ValueError):
    """Masukan tidak valid (exit 13)."""


# ---------- I/O kontrak ----------


def read_docs(lines: Iterable[str], dim: int = DIM) -> list[Doc]:
    out: list[Doc] = []
    seen: set[int] = set()
    for n, line in enumerate(lines, 1):
        line = line.strip()
        if not line:
            continue
        try:
            o = json.loads(line)
        except json.JSONDecodeError as e:
            raise InputError(f"baris {n}: JSON tidak valid: {e}") from e
        pk = o.get("post_pk")
        vec = o.get("vec")
        if not isinstance(pk, int) or isinstance(pk, bool):
            raise InputError(f"baris {n}: post_pk wajib bilangan bulat")
        if not isinstance(vec, list) or len(vec) != dim:
            raise InputError(f"baris {n}: vec wajib {dim} dimensi")
        if pk in seen:
            continue
        seen.add(pk)
        out.append(Doc(pk, str(o.get("text") or ""), [float(x) for x in vec]))
    return out


def sample_docs(docs: Sequence[Doc], n_max: int, seed: int) -> list[Doc]:
    """Sampel deterministik: urutkan post_pk dulu (urutan masukan tidak berpengaruh), lalu
    random.Random(seed).sample. Hasil diurutkan post_pk."""
    ordered = sorted(docs, key=lambda d: d.post_pk)
    if len(ordered) <= n_max:
        return ordered
    picked = random.Random(seed).sample(ordered, n_max)
    return sorted(picked, key=lambda d: d.post_pk)


def write_result(w: TextIO, res: FitResult, seed: int, sample_n: int, input_n: int) -> None:
    def emit(o: dict) -> None:
        w.write(json.dumps(o, ensure_ascii=False, separators=(",", ":")) + "\n")

    emit({"type": "meta", "seed": seed, "sample_n": sample_n, "input_n": input_n,
          "params": res.params, "versions": res.versions})
    for t in res.topics:
        emit({"type": "topic", "topic_id": t.topic_id, "label": t.label, "keywords": t.keywords,
              "size": t.size, "centroid": [round(x, 6) for x in t.centroid],
              "min_similarity": round(t.min_similarity, 6)})
    outliers = 0
    for pk, tid, sim in res.assign:
        if tid == OUTLIER:
            outliers += 1
        emit({"type": "assign", "post_pk": pk, "topic_id": tid, "similarity": round(sim, 6)})
    emit({"type": "done", "topics": len(res.topics), "outliers": outliers})
    w.flush()


# ---------- logika murni (diuji tanpa BERTopic) ----------


def l2norm(v: Sequence[float]) -> list[float]:
    s = math.sqrt(sum(x * x for x in v))
    if s == 0:
        return [0.0] * len(v)
    return [x / s for x in v]


def dot(a: Sequence[float], b: Sequence[float]) -> float:
    return sum(x * y for x, y in zip(a, b))


def centroids(docs: Sequence[Doc], labels: Sequence[int]) -> dict[int, list[float]]:
    """Centroid per topik (outlier -1 dilewati): rata-rata vektor ter-normalisasi, lalu normalisasi."""
    acc: dict[int, list[float]] = {}
    for d, t in zip(docs, labels):
        if t == OUTLIER:
            continue
        v = l2norm(d.vec)
        a = acc.setdefault(t, [0.0] * len(v))
        for i, x in enumerate(v):
            a[i] += x
    return {t: l2norm(a) for t, a in sorted(acc.items())}


def make_label(keywords: Sequence[str], n: int = 3) -> str:
    kws = [k for k in keywords if k and k.strip()][:n]
    return " · ".join(kws) if kws else "(tanpa label)"


def percentile(xs: Sequence[float], p: float) -> float:
    if not xs:
        return 0.0
    s = sorted(xs)
    k = (len(s) - 1) * p
    lo = math.floor(k)
    hi = math.ceil(k)
    if lo == hi:
        return s[lo]
    return s[lo] + (s[hi] - s[lo]) * (k - lo)


def build_result(docs: Sequence[Doc], labels: Sequence[int], keywords: dict[int, list[str]],
                 min_sim_pct: float = 0.05) -> tuple[list[Topic], list[tuple[int, int, float]]]:
    """Topik + penugasan sampel dari label klaster BERTopic. min_similarity per topik = persentil
    `min_sim_pct` kemiripan anggota ke centroid-nya (dipakai Go sebagai ambang outlier)."""
    cents = centroids(docs, labels)
    sims: dict[int, list[float]] = {t: [] for t in cents}
    assign: list[tuple[int, int, float]] = []
    for d, t in zip(docs, labels):
        if t == OUTLIER or t not in cents:
            assign.append((d.post_pk, OUTLIER, 0.0))
            continue
        s = dot(l2norm(d.vec), cents[t])
        sims[t].append(s)
        assign.append((d.post_pk, t, s))
    topics = []
    for t, c in cents.items():
        kws = keywords.get(t, [])
        topics.append(Topic(t, make_label(kws), list(kws[:10]), len(sims[t]), c, percentile(sims[t], min_sim_pct)))
    return topics, assign


# ---------- BERTopic ----------

FitFn = Callable[[list[Doc], int, argparse.Namespace], tuple[list[int], dict[int, list[str]], dict, dict]]


def fit_bertopic(docs: list[Doc], seed: int, a: argparse.Namespace):
    """Fit BERTopic dengan embedding yang sudah ada. Impor lambat (berat)."""
    import importlib.metadata as md

    import numpy as np
    from bertopic import BERTopic
    from hdbscan import HDBSCAN
    from sklearn.feature_extraction.text import CountVectorizer
    from umap import UMAP

    emb = np.asarray([l2norm(d.vec) for d in docs], dtype=np.float32)
    params = {
        "umap": {"n_neighbors": a.n_neighbors, "n_components": 5, "min_dist": 0.0, "metric": "cosine",
                 "random_state": seed},
        "hdbscan": {"min_cluster_size": a.min_topic_size, "metric": "euclidean",
                    "cluster_selection_method": "eom"},
        "vectorizer": {"ngram_range": [1, 2], "min_df": a.min_df, "stop_words": "id+en ringkas"},
        "calculate_probabilities": False,
        "nr_topics": a.nr_topics or None,
    }
    umap = UMAP(n_neighbors=a.n_neighbors, n_components=5, min_dist=0.0, metric="cosine", random_state=seed,
                low_memory=True)
    hdb = HDBSCAN(min_cluster_size=a.min_topic_size, metric="euclidean", cluster_selection_method="eom",
                  prediction_data=False)
    vec = CountVectorizer(ngram_range=(1, 2), min_df=a.min_df,
                          stop_words=STOPWORDS, token_pattern=r"(?u)\b[^\W\d_][\w-]{2,}\b")
    model = BERTopic(embedding_model=None, umap_model=umap, hdbscan_model=hdb, vectorizer_model=vec,
                     calculate_probabilities=False, nr_topics=a.nr_topics or None, verbose=False)
    labels, _ = model.fit_transform([d.text for d in docs], embeddings=emb)
    keywords: dict[int, list[str]] = {}
    for t in sorted(set(int(x) for x in labels)):
        if t == OUTLIER:
            continue
        words = model.get_topic(t) or []
        keywords[t] = [str(w) for w, _ in words if w]
    versions = {}
    for p in ("bertopic", "umap-learn", "hdbscan", "scikit-learn", "numpy"):
        try:
            versions[p] = md.version(p)
        except md.PackageNotFoundError:
            versions[p] = "?"
    return [int(x) for x in labels], keywords, params, versions


def run(inp: TextIO, out: TextIO, a: argparse.Namespace, fit: FitFn = fit_bertopic) -> int:
    docs = read_docs(inp)
    if len(docs) < a.min_docs:
        raise InputError(f"hanya {len(docs)} post ber-embedding; minimal {a.min_docs} untuk fit topik")
    sample = sample_docs(docs, a.sample_max, a.seed)
    labels, keywords, params, versions = fit(sample, a.seed, a)
    if len(labels) != len(sample):
        raise RuntimeError("jumlah label tidak sama dengan jumlah dokumen")
    topics, assign = build_result(sample, labels, keywords)
    params = dict(params)
    params["sample_max"] = a.sample_max
    params["min_similarity_percentile"] = 0.05
    write_result(out, FitResult(topics, assign, params, versions), a.seed, len(sample), len(docs))
    return 0


def parse_args(argv: Sequence[str] | None = None) -> argparse.Namespace:
    ap = argparse.ArgumentParser(description="Fit BERTopic (Opini M4) dari embedding e5 yang ada")
    ap.add_argument("--in", dest="inp", default="-", help="JSONL masukan (- = stdin)")
    ap.add_argument("--out", default="-", help="JSONL keluaran (- = stdout)")
    ap.add_argument("--seed", type=int, default=42)
    ap.add_argument("--sample-max", type=int, default=DEFAULT_SAMPLE_MAX)
    ap.add_argument("--min-topic-size", type=int, default=15)
    ap.add_argument("--n-neighbors", type=int, default=15)
    ap.add_argument("--min-df", type=int, default=1, help="min_df CountVectorizer atas dokumen per-topik (c-TF-IDF)")
    ap.add_argument("--nr-topics", type=int, default=0, help="0 = otomatis (tanpa reduksi)")
    ap.add_argument("--min-docs", type=int, default=50)
    a = ap.parse_args(argv)
    if a.sample_max < 1 or a.sample_max > DEFAULT_SAMPLE_MAX:
        ap.error(f"--sample-max harus 1..{DEFAULT_SAMPLE_MAX}")
    return a


def _open(path: str, mode: str) -> TextIO:
    if path == "-":
        return sys.stdin if "r" in mode else sys.stdout
    return open(path, mode, encoding="utf-8", newline="\n")


def main(argv: Sequence[str] | None = None) -> int:
    for s in (sys.stdout, sys.stderr):
        try:
            s.reconfigure(encoding="utf-8")  # type: ignore[attr-defined]
        except (AttributeError, ValueError):
            pass
    a = parse_args(argv)
    try:
        with _open(a.inp, "r") as inp, _open(a.out, "w") as out:
            return run(inp, out, a)
    except InputError as e:
        print(f"bertopic_fit: masukan tidak valid: {e}", file=sys.stderr)
        return EXIT_INVALID


if __name__ == "__main__":
    sys.exit(main())
