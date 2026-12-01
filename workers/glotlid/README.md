# Worker GlotLID (deteksi bahasa batch)

Dipanggil oleh `opini lang glotlid` (lihat `internal/lang/glotlid.go`, ADR-M3-bahasa). Kontrak JSONL ada di
docstring `glotlid_worker.py`. Dependensi dipin di `uv.lock`. Venv berada di `E:\opini-data\venv\glotlid`
(`UV_PROJECT_ENVIRONMENT`), cache uv di `E:\uv\cache`, model di
`E:\opini-data\models\glotlid\e9592e0a\model_v4.ftz` (`opini lang glotlid --download`).

Uji (Git Bash):

    export UV_CACHE_DIR='E:\uv\cache' UV_PROJECT_ENVIRONMENT='E:\opini-data\venv\glotlid' PYTHONUTF8=1
    export GLOTLID_MODEL='E:\opini-data\models\glotlid\e9592e0a\model_v4.ftz'   # opsional: uji model asli
    uv sync --frozen && uv run --frozen python -I -m pytest -q
