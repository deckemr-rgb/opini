# /// script
# requires-python = ">=3.11"
# dependencies = ["krippendorff==0.8.1", "numpy==2.2.6"]
# ///
"""Verifikasi nilai referensi α Krippendorff di testdata/krippendorff_ref.json (M4).

Menghitung ulang α nominal & ordinal setiap kasus dengan paket PyPI krippendorff==0.8.1 dan
membandingkannya dengan angka yang dipakai test Go (internal/analysis/analysis_test.go).
Juga memeriksa contoh baku Krippendorff (2011) §C: nominal .743, ordinal .815.

Jalankan: uv run --no-project --with krippendorff==0.8.1 --with numpy==2.2.6 python -I scripts/ref/krippendorff_ref.py testdata/krippendorff_ref.json
Keluar 0 bila semua cocok (toleransi 1e-9).
"""
import json
import math
import sys

import krippendorff
import numpy as np


def alpha(data, level, k):
    arr = np.array([[np.nan if v is None else float(v) for v in row] for row in data])
    try:
        a = krippendorff.alpha(reliability_data=arr, level_of_measurement=level,
                               value_domain=list(range(1, k + 1)))
    except (ValueError, ZeroDivisionError):
        return None
    return None if math.isnan(a) else float(a)


def main(path):
    with open(path, encoding="utf-8") as f:
        ref = json.load(f)
    gagal = 0
    for c in ref["kasus"]:
        for lv in ("nominal", "ordinal"):
            got, want = alpha(c["data"], lv, c["k"]), c.get(lv)
            ok = (got is None and want is None) or (got is not None and want is not None and abs(got - want) <= 1e-9)
            if not ok:
                gagal += 1
                print(f"BEDA {c['name']} {lv}: paket {got} vs fixture {want}")
    n = None
    k2011 = [[1, 2, 3, 3, 2, 1, 4, 1, 2, n, n, n],
             [1, 2, 3, 3, 2, 2, 4, 1, 2, 5, n, 3],
             [n, 3, 3, 3, 2, 3, 4, 2, 2, 5, 1, n],
             [1, 2, 3, 3, 2, 4, 4, 1, 2, 5, 1, n]]
    for lv, pub in (("nominal", 0.743), ("ordinal", 0.815)):
        a = alpha(k2011, lv, 5)
        print(f"Krippendorff 2011 {lv}: {a!r} (publikasi {pub})")
        if a is None or round(a, 3) != pub:
            gagal += 1
    print(f"{len(ref['kasus'])} kasus, {gagal} beda")
    return 1 if gagal else 0


if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf-8")
    sys.exit(main(sys.argv[1]))
