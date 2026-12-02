# /// script
# requires-python = ">=3.12,<3.13"
# dependencies = ["pandas==3.1.2", "pyreadstat==1.3.8"]
# ///
"""Convert masked JSONL to SPSS/Stata parts and verify all values and value labels."""
import json
import sys
from pathlib import Path

import pandas as pd
import pyreadstat

COLUMNS = ("post_id", "kanal", "bahasa", "author_hash", "teks", "url_public",
           "sentimen", "model", "waktu_utc", "ditarik")
LABELS = {"sentimen": {0: "Belum tersedia", 1: "Negatif", 2: "Netral", 3: "Positif"},
          "ditarik": {0: "Aktif", 1: "Ditarik"}}


def write_part(folder, number, records):
    name = "data" if number == 1 else f"data-{number:04}"
    frame = pd.DataFrame(records, columns=COLUMNS)
    for col in COLUMNS:
        if col in LABELS:
            frame[col] = frame[col].astype("int32")
        else:
            frame[col] = frame[col].astype("object")
    # Stata fixed strings hold at most 2045 bytes. Split long strings at
    # Unicode boundaries, preserving the full content in numbered columns.
    for col in COLUMNS:
        if col in LABELS:
            continue
        extra = []
        for i, val in enumerate(frame[col]):
            if len(val.encode()) <= 1800:
                continue
            pieces = []
            part, size = [], 0
            for char in val:
                n = len(char.encode())
                if size + n > 1800:
                    pieces.append("".join(part))
                    part, size = [], 0
                part.append(char)
                size += n
            pieces.append("".join(part))
            frame.at[i, col] = pieces[0]
            for k, piece in enumerate(pieces[1:]):
                if k == len(extra):
                    extra.append([""] * len(frame))
                extra[k][i] = piece
        for k, values in enumerate(extra, 2):
            frame[f"{col}_{k}"] = values
    for ext, writer, reader in (("sav", pyreadstat.write_sav, pyreadstat.read_sav),
                                ("dta", pyreadstat.write_dta, pyreadstat.read_dta)):
        path = folder / f"{name}.{ext}"
        writer(frame, str(path), variable_value_labels=LABELS)
        check, meta = reader(str(path))
        if meta.variable_value_labels != LABELS or list(check.columns) != list(frame.columns):
            raise ValueError(f"metadata {ext} berbeda")
        for col in frame.columns:
            if check[col].tolist() != frame[col].tolist():
                raise ValueError(f"isi {ext} berbeda di kolom {col}")


def main(folder):
    records, number, count, nbytes = [], 0, 0, 0
    for line in sys.stdin.buffer:
        record = json.loads(line)
        records.append(record)
        count += 1
        nbytes += len(line)
        if len(records) == 10000 or nbytes >= 16 * 1024 * 1024:
            number += 1
            write_part(folder, number, records)
            records.clear()
            nbytes = 0
    if records or number == 0:
        number += 1
        write_part(folder, number, records)
    print(json.dumps({"type": "done", "rows": count, "parts": number}))


if __name__ == "__main__":
    main(Path(sys.argv[1]))
