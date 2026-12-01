#!/usr/bin/env bash
# Bangun ulang testdata/tiktok/*.jsonl dari testdata/tiktok/raw lewat worker + klien tiruan (tanpa jaringan).
# Pakai: bash workers/tiktok/tests/regen_fixtures.sh   (venv: E:\opini-data\venv\tiktok)
set -euo pipefail
cd "$(dirname "$0")/.."
PY="${PY:-/e/opini-data/venv/tiktok/Scripts/python.exe}"
T=../../testdata/tiktok
export OPINI_TIKTOK_FAKE="$PWD/tests/fake_client.py" FAKE_TIKTOK_MODE=ok
mk(){ printf '{"type":"request","contract":1,"platform":"tiktok","collector":"tiktokapi","run_id":1,"query":"%s","limit":%s,"deep":%s,"tmp_dir":"x","account":{"id":1,"label":"fixture","secret":"Cookie: sessionid=0000000000anon; msToken=anon_token_000000"}}\n' "$1" "$2" "$3"; }
(mk banjir 50 false; sleep 1) | "$PY" -I -X utf8 -u tiktok.py > $T/search_banjir.jsonl
(mk '#banjir' 8 false; sleep 1) | "$PY" -I -X utf8 -u tiktok.py > $T/hashtag_banjir_limit8.jsonl
(mk banjir 100 true; sleep 1) | "$PY" -I -X utf8 -u tiktok.py > $T/deep_banjir.jsonl
