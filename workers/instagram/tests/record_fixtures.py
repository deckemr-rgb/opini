"""Rekam fixture kontrak testdata/instagram/*.jsonl: stdout ASLI worker (proses penuh) atas skenario respons
anonim tests/scenarios/*.json (klien tiruan, tanpa jaringan/login).

Jalankan: E:\\opini-data\\venv\\instagram\\Scripts\\python.exe -I -X utf8 tests/record_fixtures.py
"""

import json
import os
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
REPO = os.path.dirname(os.path.dirname(ROOT))
OUT = os.path.join(REPO, "testdata", "instagram")
SECRET = "Cookie: sessionid=1234567890%3AanonAnonAnon%3A12%3AAYanonAnonAnon"

CASES = {
    "hashtag_recent.jsonl": ("hashtag.json", {"query": "#banjirjakarta", "sort_mode": "latest", "limit": 100}),
    "hashtag_deep.jsonl": ("hashtag.json", {"query": "#banjirjakarta", "limit": 100, "deep": True}),
    "keyword_reels.jsonl": ("reels.json", {"query": "banjir jakarta", "variant": "banjir jakarta", "limit": 100}),
    "limit_truncated.jsonl": ("hashtag.json", {"query": "banjirjakarta", "limit": 2}),
}


def main() -> None:
    os.makedirs(OUT, exist_ok=True)
    for name, (scen, req) in CASES.items():
        r = {"type": "request", "contract": 1, "platform": "instagram", "collector": "instagrapi", "run_id": 1,
             "tmp_dir": "", "account": {"id": 1, "label": "anon", "secret": SECRET}}
        r.update(req)
        env = dict(os.environ, OPINI_IG_FAKE=os.path.join(HERE, "scenarios", scen))
        p = _run_open_stdin(r, env)  # stdin terbuka seperti runner (EOF = cancel)
        assert p.returncode == 0, p.stderr.decode("utf-8", "replace")
        assert b"AYanon" not in p.stdout + p.stderr
        with open(os.path.join(OUT, name), "wb") as f:
            f.write(p.stdout.replace(b"\r\n", b"\n"))
        print(name, p.stdout.count(b'"type":"item"'), "item")


def _run_open_stdin(r, env):
    proc = subprocess.Popen([sys.executable, "-I", "-X", "utf8", "-u", os.path.join(ROOT, "instagram.py")],
                            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=env)
    proc.stdin.write((json.dumps(r) + "\n").encode())
    proc.stdin.flush()
    out = proc.stdout.read()
    err = proc.stderr.read()
    proc.wait(60)
    proc.stdin.close()
    return subprocess.CompletedProcess(proc.args, proc.returncode, out, err)


if __name__ == "__main__":
    main()
