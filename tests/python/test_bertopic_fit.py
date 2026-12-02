"""Test logika murni ml/bertopic_fit.py (tanpa BERTopic; fit diganti fungsi palsu).

Jalankan:  uv run --no-project --python 3.12 --with pytest==9.2.0 python -I -m pytest tests/python -q
"""

from __future__ import annotations

import argparse
import importlib.util
import io
import json
import math
import pathlib
import sys

import pytest

ROOT = pathlib.Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("bertopic_fit", ROOT / "ml" / "bertopic_fit.py")
bf = importlib.util.module_from_spec(spec)
assert spec.loader is not None
sys.modules["bertopic_fit"] = bf
spec.loader.exec_module(bf)

DIM = bf.DIM


def vec(*head: float) -> list[float]:
    v = [0.0] * DIM
    for i, x in enumerate(head):
        v[i] = x
    return v


def line(pk: int, text: str, v: list[float]) -> str:
    return json.dumps({"post_pk": pk, "text": text, "vec": v})


def test_read_docs_validasi_dan_dedup():
    docs = bf.read_docs([line(2, "b", vec(1)), "", line(1, "a", vec(0, 1)), line(2, "dup", vec(1))])
    assert [d.post_pk for d in docs] == [2, 1]
    with pytest.raises(bf.InputError):
        bf.read_docs([json.dumps({"post_pk": 1, "vec": [1.0]})])
    with pytest.raises(bf.InputError):
        bf.read_docs(["{bukan json"])
    with pytest.raises(bf.InputError):
        bf.read_docs([json.dumps({"post_pk": "1", "vec": vec(1)})])


def test_sample_deterministik_tak_tergantung_urutan():
    docs = [bf.Doc(i, str(i), vec(1)) for i in range(1000)]
    a = bf.sample_docs(docs, 100, seed=7)
    b = bf.sample_docs(list(reversed(docs)), 100, seed=7)
    c = bf.sample_docs(docs, 100, seed=8)
    assert [d.post_pk for d in a] == [d.post_pk for d in b]
    assert [d.post_pk for d in a] != [d.post_pk for d in c]
    assert len(a) == 100 and a == sorted(a, key=lambda d: d.post_pk)
    # di bawah batas → semua, terurut
    assert [d.post_pk for d in bf.sample_docs(docs[:5][::-1], 100, 1)] == [0, 1, 2, 3, 4]


def test_centroid_normal_dan_outlier_dilewati():
    docs = [bf.Doc(1, "", vec(2, 0)), bf.Doc(2, "", vec(0, 3)), bf.Doc(3, "", vec(5, 5))]
    c = bf.centroids(docs, [0, 0, -1])
    assert list(c) == [0]
    assert math.isclose(c[0][0], 1 / math.sqrt(2)) and math.isclose(c[0][1], 1 / math.sqrt(2))
    assert math.isclose(sum(x * x for x in c[0]), 1.0)


def test_label_dan_persentil():
    assert bf.make_label(["ppn", "pajak", "", "naik", "harga"]) == "ppn · pajak · naik"
    assert bf.make_label([]) == "(tanpa label)"
    assert bf.percentile([0.1, 0.2, 0.3, 0.4, 0.5], 0.0) == 0.1
    assert math.isclose(bf.percentile([0.0, 1.0], 0.25), 0.25)
    assert bf.percentile([], 0.5) == 0.0


def fake_fit(docs, seed, a):
    # dua klaster menurut sumbu dominan; dokumen "derau" → outlier
    labels = []
    for d in docs:
        if d.text == "derau":
            labels.append(-1)
        else:
            labels.append(0 if d.vec[0] >= d.vec[1] else 1)
    return labels, {0: ["ppn", "pajak", "naik"], 1: ["banjir", "jakarta"]}, {"palsu": True, "seed": seed}, {"bertopic": "palsu"}


def args(**kw):
    a = bf.parse_args([])
    for k, v in kw.items():
        setattr(a, k, v)
    return a


def test_run_kontrak_jsonl():
    rows = []
    for i in range(30):
        rows.append(line(100 + i, "pajak", vec(1, 0.1 * (i % 3))))
        rows.append(line(200 + i, "banjir", vec(0.1 * (i % 3), 1)))
    rows.append(line(999, "derau", vec(0, 0, 1)))
    out = io.StringIO()
    rc = bf.run(io.StringIO("\n".join(rows)), out, args(min_docs=10, seed=5), fit=fake_fit)
    assert rc == 0
    objs = [json.loads(x) for x in out.getvalue().splitlines()]
    assert objs[0]["type"] == "meta" and objs[0]["seed"] == 5 and objs[0]["sample_n"] == 61
    assert objs[0]["params"]["sample_max"] == 200_000
    topics = [o for o in objs if o["type"] == "topic"]
    assert [t["topic_id"] for t in topics] == [0, 1]
    assert topics[0]["label"] == "ppn · pajak · naik" and topics[0]["size"] == 30
    assert len(topics[0]["centroid"]) == DIM
    assert 0 < topics[0]["min_similarity"] <= 1
    asg = {o["post_pk"]: o for o in objs if o["type"] == "assign"}
    assert asg[999]["topic_id"] == -1
    assert asg[100]["topic_id"] == 0 and asg[205]["topic_id"] == 1
    assert objs[-1] == {"type": "done", "topics": 2, "outliers": 1}


def test_run_terlalu_sedikit_exit13(tmp_path):
    p = tmp_path / "in.jsonl"
    p.write_text(line(1, "a", vec(1)) + "\n", encoding="utf-8")
    rc = bf.main(["--in", str(p), "--out", str(tmp_path / "out.jsonl")])
    assert rc == bf.EXIT_INVALID


def test_sample_max_dibatasi():
    with pytest.raises(SystemExit):
        bf.parse_args(["--sample-max", "200001"])
    assert isinstance(bf.parse_args(["--sample-max", "5"]), argparse.Namespace)
