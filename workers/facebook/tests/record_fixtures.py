"""Rekam fixture kontrak testdata/facebook/*.jsonl: stdout ASLI worker (facebook.py) atas skenario anonim
tests/scenarios/*.json lewat klien tiruan fbfake (OPINI_FB_FAKE). Tanpa jaringan/login.

Jalankan (venv facebook): python -I -X utf8 tests/record_fixtures.py
"""

from __future__ import annotations

import json
import os
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
WORKER = os.path.join(os.path.dirname(HERE), "facebook.py")
REPO = os.path.abspath(os.path.join(HERE, "..", "..", ".."))
OUT = os.path.join(REPO, "testdata", "facebook")
SECRET = "Cookie: c_user=900000000099; xs=12%3AanonAnonAnonXs%3A2%3A1700000000%3A-1%3A-1; fr=0anonFrAnon"

CASES = {
    "search_latest.jsonl": ("search.json", {"query": "banjir jakarta", "sort_mode": "latest", "limit": 100}),
    "search_since.jsonl": ("search.json", {"query": "banjir jakarta", "sort_mode": "latest", "limit": 100,
                                           "since": "2026-11-24T00:00:00Z", "until": "2026-12-01T00:00:00Z"}),
    "deep_comments.jsonl": ("deep.json", {"query": "banjir jakarta", "sort_mode": "top", "limit": 100, "deep": True}),
    "limit_truncated.jsonl": ("search.json", {"query": "banjir jakarta", "sort_mode": "latest", "limit": 2}),
}


def run_worker(scenario: str, req: dict, cancel_after_first: bool = False, timeout: float = 120,
               secret: str = SECRET) -> tuple[int, bytes, bytes]:
    """Jalankan worker seperti runner: stdin TETAP terbuka (EOF = cancel) sampai worker selesai.
    cancel_after_first: kirim {"type":"cancel"} begitu baris stdout pertama muncul."""
    env = {k: v for k, v in os.environ.items() if not k.startswith("OPINI_")}
    env["OPINI_FB_FAKE"] = os.path.join(HERE, "scenarios", scenario)
    full = {"type": "request", "contract": 1, "platform": "facebook", "collector": "fbgql", "run_id": 1,
            "account": {"id": 1, "label": "fb1", "secret": secret}, **req}
    pr = subprocess.Popen([sys.executable, "-I", "-X", "utf8", "-u", WORKER], stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=env)
    nl = b"\n"
    pr.stdin.write(json.dumps(full, ensure_ascii=False).encode("utf-8") + nl)
    pr.stdin.flush()
    out = []
    for line in pr.stdout:
        out.append(line)
        if cancel_after_first and len(out) == 1:
            try:
                pr.stdin.write(b'{"type":"cancel"}' + nl)
                pr.stdin.flush()
            except OSError:
                pass
    try:
        pr.stdin.close()
    except OSError:
        pass
    err = pr.stderr.read()
    rc = pr.wait(timeout=timeout)
    return rc, b"".join(out).replace(b"\r" + nl, nl), err


def main() -> None:
    os.makedirs(OUT, exist_ok=True)
    for name, (sc, req) in CASES.items():
        rc, out, err = run_worker(sc, req)
        if rc != 0:
            raise SystemExit(f"{name}: exit {rc}: {err.decode('utf-8', 'replace')[-500:]}")
        with open(os.path.join(OUT, name), "wb") as f:
            f.write(out)
        print("tulis", name, out.count(b"\n"), "baris")


if __name__ == "__main__":
    main()
