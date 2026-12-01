"""Kontrak JSONL v1: baca Request, tulis item/checkpoint/log/done, pantau cancel/EOF di stdin."""

from __future__ import annotations

import json
import sys
import threading
from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import IO, Any

EXIT_OK = 0
EXIT_RETRY = 1  # galat tak dikenal: runner boleh mengulang
EXIT_RATE_LIMIT = 10
EXIT_BANNED = 11
EXIT_PLATFORM = 12
EXIT_BAD_INPUT = 13


class WorkerError(Exception):
    """Galat yang dipetakan ke kode exit kontrak. Pesan harus bebas rahasia/data pribadi."""

    code = EXIT_RETRY

    def __init__(self, msg: str):
        super().__init__(msg)
        self.msg = msg


class BadInput(WorkerError):
    code = EXIT_BAD_INPUT


class RateLimited(WorkerError):
    code = EXIT_RATE_LIMIT


class AccountBlocked(WorkerError):
    """Akun diblokir/checkpoint/sesi kedaluwarsa → runner menandai akun dan pindah akun."""

    code = EXIT_BANNED


class PlatformChanged(WorkerError):
    code = EXIT_PLATFORM


class Retryable(WorkerError):
    code = EXIT_RETRY


@dataclass
class Account:
    id: int
    label: str
    secret: str = field(repr=False)  # JANGAN pernah dicetak

    def __repr__(self) -> str:  # jaring pengaman: repr tanpa rahasia
        return f"Account(id={self.id}, label=<disembunyikan>)"


@dataclass
class Request:
    query: str
    since: datetime | None
    until: datetime | None
    sort_mode: str
    limit: int
    cursor: str
    deep: bool
    tmp_dir: str
    run_id: int
    account: Account | None = field(repr=False, default=None)


def _parse_time(v: Any, name: str) -> datetime | None:
    if v in (None, ""):
        return None
    if not isinstance(v, str):
        raise BadInput(f"{name} bukan string waktu RFC3339")
    s = v.strip()
    if s.endswith("Z") or s.endswith("z"):
        s = s[:-1] + "+00:00"
    try:
        t = datetime.fromisoformat(s)
    except ValueError:
        raise BadInput(f"{name} bukan RFC3339: {v[:40]!r}") from None
    if t.tzinfo is None:
        t = t.replace(tzinfo=timezone.utc)
    return t.astimezone(timezone.utc)


def parse_request(line: bytes | str) -> Request:
    """Mengurai baris pertama stdin. BadInput bila tidak sah (exit 13)."""
    if isinstance(line, bytes):
        try:
            line = line.decode("utf-8-sig")
        except UnicodeDecodeError:
            raise BadInput("request bukan UTF-8") from None
    line = line.strip()
    if not line:
        raise BadInput("stdin kosong: request tidak ada")
    try:
        obj = json.loads(line)
    except json.JSONDecodeError:
        raise BadInput("request bukan JSON") from None
    if not isinstance(obj, dict):
        raise BadInput("request bukan objek JSON")
    if obj.get("type", "request") != "request":
        raise BadInput("baris pertama bukan request")
    contract = obj.get("contract", 1)
    if contract not in (1, None):
        raise BadInput(f"versi kontrak {contract!r} tidak didukung")
    q = str(obj.get("variant") or "").strip() or str(obj.get("query") or "").strip()
    if not q:
        raise BadInput("query kosong")
    if len(q) > 500:
        raise BadInput("query terlalu panjang (maks 500 karakter)")
    try:
        limit = int(obj.get("limit") or 100)
    except (TypeError, ValueError):
        raise BadInput("limit bukan bilangan bulat") from None
    if limit < 1:
        limit = 1
    since = _parse_time(obj.get("since"), "since")
    until = _parse_time(obj.get("until"), "until")
    if since and until and since >= until:
        raise BadInput("rentang tanggal kosong (since ≥ until)")
    sort_mode = str(obj.get("sort_mode") or "latest").strip().lower()
    acc = None
    a = obj.get("account")
    if isinstance(a, dict):
        try:
            acc = Account(id=int(a.get("id") or 0), label=str(a.get("label") or ""), secret=str(a.get("secret") or ""))
        except (TypeError, ValueError):
            raise BadInput("account tidak sah") from None
    try:
        run_id = int(obj.get("run_id") or 0)
    except (TypeError, ValueError):
        run_id = 0
    return Request(
        query=q,
        since=since,
        until=until,
        sort_mode=sort_mode,
        limit=limit,
        cursor=str(obj.get("cursor") or ""),
        deep=bool(obj.get("deep")),
        tmp_dir=str(obj.get("tmp_dir") or ""),
        run_id=run_id,
        account=acc,
    )


def rfc3339(t: datetime | None) -> str:
    if t is None:
        return "0001-01-01T00:00:00Z"
    if t.tzinfo is None:
        t = t.replace(tzinfo=timezone.utc)
    return t.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


class Emitter:
    """Penulis JSONL ke stdout (UTF-8, satu objek per baris, flush per baris, aman antar-thread)."""

    def __init__(self, out: IO[bytes] | None = None):
        self._out = out if out is not None else sys.stdout.buffer
        self._lock = threading.Lock()
        self.count = 0
        self.last_cursor = ""

    def _write(self, obj: dict) -> None:
        b = (json.dumps(obj, ensure_ascii=False, separators=(",", ":")) + "\n").encode("utf-8")
        with self._lock:
            self._out.write(b)
            self._out.flush()

    def item(self, it: dict) -> None:
        self._write({"type": "item", **it})
        self.count += 1

    def checkpoint(self, cursor: str) -> None:
        if cursor:
            self.last_cursor = cursor
            self._write({"type": "checkpoint", "cursor": cursor})

    def log(self, level: str, msg: str) -> None:
        self._write({"type": "log", "level": level, "msg": msg})

    def done(self, truncated: bool) -> None:
        self._write({"type": "done", "count": self.count, "truncated": bool(truncated)})


class StdinWatcher(threading.Thread):
    """Membaca baris kontrol stdin setelah request. `cancel` atau EOF → event `cancelled` di-set."""

    def __init__(self, stream: IO[bytes]):
        super().__init__(name="stdin-watcher", daemon=True)
        self._stream = stream
        self.cancelled = threading.Event()

    def run(self) -> None:
        try:
            for raw in self._stream:
                try:
                    obj = json.loads(raw.decode("utf-8-sig").strip() or "{}")
                except (UnicodeDecodeError, json.JSONDecodeError):
                    continue
                if isinstance(obj, dict) and obj.get("type") == "cancel":
                    break
        except (OSError, ValueError):
            pass
        self.cancelled.set()
