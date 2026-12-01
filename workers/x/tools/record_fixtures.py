"""Merekam fixture kontrak testdata/x/*.jsonl dengan menjalankan worker (mode replay, tanpa jaringan/akun)
atas respons SearchTimeline anonim di tests/data. Pemakaian: python -I -X utf8 tools/record_fixtures.py"""

from __future__ import annotations

import json
import os
import subprocess
import sys
import tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DATA = os.path.join(ROOT, "tests", "data")
OUT = os.path.join(ROOT, "..", "..", "testdata", "x")

CASES = {
    "banjir_latest.jsonl": ({"pages": ["search_p1.json", "search_p2.json"]},
                            {"query": "banjir jakarta", "sort_mode": "latest", "limit": 30}),
    "rentang_top.jsonl": ({"pages": ["search_p1.json"]},
                          {"query": "harga beras", "sort_mode": "top", "limit": 100,
                           "since": "2026-10-24T06:00:00Z", "until": "2026-10-24T18:00:00Z"}),
}


def main() -> int:
    os.makedirs(OUT, exist_ok=True)
    for name, (sc, rq) in CASES.items():
        with tempfile.TemporaryDirectory() as tmp:
            scp = os.path.join(tmp, "sc.json")
            sc = {"pages": [os.path.join(DATA, p) for p in sc["pages"]]}
            with open(scp, "w", encoding="utf-8") as f:
                json.dump(sc, f)
            line = json.dumps({"type": "request", "contract": 1, "platform": "x", "collector": "twscrape",
                               "run_id": 1, "tmp_dir": tmp, **rq}) + "\n"
            env = dict(os.environ, XWORKER_REPLAY=scp)
            p = subprocess.Popen([sys.executable, "-I", "-X", "utf8", "-u", os.path.join(ROOT, "x.py")],
                                 stdin=subprocess.PIPE, stdout=subprocess.PIPE, env=env)
            p.stdin.write(line.encode())
            p.stdin.flush()
            out = p.stdout.read()
            p.stdin.close()
            if p.wait() != 0:
                print(f"{name}: exit {p.returncode}", file=sys.stderr)
                return 1
        with open(os.path.join(OUT, name), "wb") as f:
            f.write(out)
        print(name, out.count(b'"type":"item"'), "item")
    return 0


if __name__ == "__main__":
    sys.exit(main())
