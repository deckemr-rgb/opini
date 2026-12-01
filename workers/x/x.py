"""Worker eksternal kanal X (twscrape) — kontrak JSONL v1 (docs/KONTRAK-WORKER.md).

Dijalankan runner opini: python -I -X utf8 -u workers/x/x.py. Request (termasuk sesi akun) dibaca dari baris
pertama stdin; hasil ditulis sebagai JSON Lines ke stdout.
"""

import os
import sys

# Matikan telemetri pustaka sebelum twscrape diimpor (twscrape mengirim event ke PostHog bila tidak dimatikan).
os.environ["TWS_TELEMETRY"] = "0"
os.environ["DO_NOT_TRACK"] = "1"
os.environ.setdefault("TWS_LOG_LEVEL", "WARNING")

# -I membuat folder skrip tidak masuk sys.path: tambahkan sendiri.
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

from xworker.main import main  # noqa: E402

if __name__ == "__main__":
    code = main()
    sys.stdout.flush()
    sys.stderr.flush()
    # os._exit: thread pemantau stdin (daemon) masih memblokir baca stdin; finalisasi interpreter biasa bisa
    # macet/crash karena kunci buffer stdin. Semua keluaran sudah di-flush.
    os._exit(code)
