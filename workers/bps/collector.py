"""Opini structured collector. Called by the registered Go collector in a River job."""

import argparse
from collections import Counter
import csv
from datetime import datetime, timezone, timedelta
from decimal import Decimal
import hashlib
import html
import io
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
from urllib.parse import urlsplit

from editions import EXP, GROUPS, YEARS, numeric, parse_pdf

HOST = "https://kendalkab.bps.go.id/id/"
JATENG = "https://jateng.bps.go.id/id/"
PDFS = {
    "dda": (
        HOST + "publication/2026/02/27/61419e6430e382c6572419d2/kabupaten-kendal-dalam-angka-2026.html",
        "Kabupaten Kendal Dalam Angka 2026",
        "2026-02-27",
    ),
    "exp": (
        HOST
        + "publication/2026/04/30/06adde8354002440ddc083de/produk-domestik-regional-bruto-kabupaten-kendal-menurut-pengeluaran-2021-2025.html",
        "PDRB Kabupaten Kendal Menurut Pengeluaran 2021–2025",
        "2026-04-30",
    ),
    "ikk": (
        JATENG
        + "publication/2026/03/11/6d98ba250768e7ca5096954b/indeks-kemahalan-konstruksi-provinsi-jawa-tengah-2025.html",
        "Indeks Kemahalan Konstruksi Provinsi Jawa Tengah 2025",
        "2026-09-16",
    ),
}
BRS = HOST + "pressrelease/2025/02/28/466/pertumbuhan-ekonomi-kabupaten-kendal--tahun-2024-.html"
DYNAMIC = {
    "gini": ("NTgjMg%3D%3D", "Gini", "indeks", YEARS),
    "air_layak_tabel2": ("MjQ4MCMy", "Air Minum Layak", "persen", [2024]),
    "sanitasi_layak_tabel2": ("MjQ3OSMy", "Sanitasi Layak", "persen", [2024]),
}
TABLES = {
    "sektor_adhk": (
        "VWtsTFNuRlpabk16TWxKaVNXcE1PRXhKT0RJclFUMDkjMyMzMzI0",
        "Harga Konstan 2010",
        "miliar rupiah",
        "ADHK 2010",
    ),
    "sektor_adhb": (
        "UzFSTVVXUlliME5XYzBZNUwwNVFRa3h6Y1d3M1p6MDkjMyMzMzI0",
        "Harga Berlaku",
        "miliar rupiah",
        "ADHB",
    ),
    "sektor_laju": (
        "YURKcWVFYzRNVEpsT1dSYVJXRk9RMVE0VUU1VVFUMDkjMyMzMzI0",
        "Laju Pertumbuhan",
        "persen",
        "ADHK 2010",
    ),
    "air_layak": ("TUU0eE4xbE9hMWhSVjNCSGNYaFpWRlJKUjFSTlp6MDkjMw%3D%3D", "Air Minum Layak", "persen", ""),
    "sanitasi_layak": (
        "VGtGTU5qbDFlQzl1VWxCTVNWZElXbWRhWkUwMFVUMDkjMyMzMzAw",
        "Sanitasi Layak",
        "persen",
        "",
    ),
}


def digest(b):
    return hashlib.sha256(b).hexdigest()


def packed(obj):
    return json.dumps(obj, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode()


def atomic(path, b):
    path.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as f:
        f.write(b)
        tmp = f.name
    os.replace(tmp, path)


def write_csv(path, items):
    out = io.StringIO(newline="")
    writer = csv.DictWriter(out, fieldnames=list(items[0]), lineterminator="\n")
    writer.writeheader()
    writer.writerows(items)
    atomic(path, out.getvalue().encode())


def download(url):
    if urlsplit(url).scheme != "https" or not (urlsplit(url).hostname or "").endswith(".bps.go.id"):
        raise ValueError("domain unduhan bukan BPS")
    result = subprocess.run(
        [
            "curl",
            "--silent",
            "--show-error",
            "--fail",
            "--location",
            "--proto",
            "=https",
            "--max-time",
            "25",
            "--retry",
            "1",
            url,
        ],
        capture_output=True,
        timeout=60,
    )
    if result.returncode or not result.stdout:
        raise OSError(f"unduhan BPS gagal (curl {result.returncode})")
    return result.stdout


def source_bytes(key, url):
    if key in DYNAMIC:
        from dynamic_table import capture

        _, label, _, years = DYNAMIC[key]
        return packed(capture(url, years, label))
    webpage = download(url).decode("utf8")
    if key in PDFS:
        for href, body in re.findall(r'<a[^>]+href="([^"]+)"[^>]*>(.*?)</a>', webpage, re.S):
            if "Unduh Publikasi" in re.sub(r"<[^>]+>", "", body):
                data = download(html.unescape(href))
                if not data.startswith(b"%PDF-"):
                    raise ValueError("unduhan bukan PDF")
                from dynamic_table import MONTHS

                dates = {}
                for row in re.findall(r"<tr[^>]*>(.*?)</tr>", webpage, re.S):
                    text = " ".join(html.unescape(re.sub("<[^>]+>", " ", row)).split())
                    m = re.fullmatch(r"Tanggal (Rilis|Revisi)\s*:\s*(\d{1,2}) (\w+) (\d{4})", text)
                    if m and m[3] in MONTHS:
                        dates[m[1]] = f"{m[4]}-{MONTHS.index(m[3]) + 1:02}-{int(m[2]):02}"
                if "Rilis" not in dates:
                    raise ValueError("tanggal rilis portal BPS tidak terbaca")
                return data, dates
        raise ValueError("tautan publikasi hilang")
    fragments = re.findall(r'self\.__next_f\.push\(\[1,"(.*?)"\]\)</script>', webpage, re.S)
    flight = "".join(json.loads('"' + fragment + '"') for fragment in fragments)
    if key == "brs2024":
        marker = '"dangerouslySetInnerHTML":{"__html":'
        for part in flight.split(marker)[1:]:
            if not part.startswith('"'):
                continue
            snippet, _ = json.JSONDecoder().raw_decode(part)
            if "Perekonomian Kabupaten Kendal" in snippet and "harga konstan 2010" in snippet:
                return packed({"abstract_html": snippet})
        raise ValueError("abstraksi resmi BRS ekonomi tidak ditemukan")
    pos = flight.find('"label_raw"')
    start = flight.rfind('{"status"', 0, pos)
    if start < 0 or pos < 0:
        raise ValueError("tabel terstruktur tidak ditemukan")
    obj, n = json.JSONDecoder().raw_decode(flight[start:])
    return flight[start : start + n].encode()


def source_plan():
    for key, (token, *_) in DYNAMIC.items():
        yield key, f"{JATENG}statistics-table/2/{token}/tabel.html"
    yield "brs2024", BRS
    for key, (url, _, _) in PDFS.items():
        yield key, url
    for code, (table, *_) in TABLES.items():
        base = HOST if code.startswith("sektor") else JATENG
        for year in YEARS:
            if year == 2024 and code in ["air_layak", "sanitasi_layak"]:
                continue
            yield f"{code}-{year}", f"{base}statistics-table/3/{table}/tabel.html?year={year}"


def collect_item(key, url, raw, access, portal=None):
    observations = []
    date = PDFS[key][2] if key in PDFS else ""

    def put(code, year, raw_value, unit, dim, pointer, basis="", method="", producer="BPS", revision=""):
        v = numeric(raw_value)
        if unit == "persen" and code not in ["sektor_laju", "pertumbuhan"] and not 0 <= v <= 100:
            raise ValueError("persen di luar batas")
        if not revision and key == "exp" and year >= 2024 and code not in ["penduduk", "penduduk_laju"]:
            revision = "**" if year == 2025 else "*"
        ident = ["3324", code, dim, str(year), unit, basis, method]
        observations.append(
            dict(
                region_code="3324",
                region_name="Kabupaten Kendal",
                indicator=code,
                indicator_name=code.replace("_", " "),
                dimension=dim,
                year=year,
                period=f"{year}-03"
                if "Susenas Maret" in method
                else f"{year}-08"
                if "Sakernas Agustus" in method
                else str(year),
                frequency="tahunan",
                raw_value=raw_value,
                value=str(v),
                unit=unit,
                scale="1000000000"
                if unit == "miliar rupiah"
                else "1000"
                if unit.startswith("ribu ")
                else "1",
                price_basis=basis,
                method=method,
                origin="BPS",
                revision=revision,
                source_id=key,
                pointer=pointer,
                producer=producer,
                release_date=date,
                observation_id=digest(packed(ident)),
            )
        )

    vintage_rule = "Tanggal rilis/pembaruan pada sumber."
    if portal:
        date = portal.get("Revisi") or portal["Rilis"]
        if key in ("exp", "ikk"):
            # Indexed portal copies and the live catalog disagree on the revision day.
            # Without an older, byte-identical archived edition, these cells become
            # eligible only on the day the collected bytes were actually verified.
            date = access[:10]
            vintage_rule = "Tanggal akses berkas; tanggal revisi katalog live berbeda dari katalog terindeks (16 September 2026)."
    if key in DYNAMIC:
        code = key.removesuffix("_tabel2")
        pages = json.loads(raw)
        for page in pages:
            title = " ".join(page["header"].split())
            date = page["release_date"]
            if str(page["year"]) not in title:
                raise ValueError("tahun header tabel berbeda")
            cells = [r for r in page["table_rows"] if len(r) == 2 and r[0] == "3324 Kabupaten Kendal"]
            if len(cells) != 1:
                raise ValueError("identitas baris 3324 tidak unik")
            put(
                code,
                page["year"],
                cells[0][1],
                DYNAMIC[key][2],
                "Total",
                f"tahun {page['year']}; baris 3324 Kabupaten Kendal; kolom 2",
                method="Susenas; mengikuti definisi tabel BPS",
            )
        title = DYNAMIC[key][1] + " menurut kabupaten/kota di Provinsi Jawa Tengah"
    elif key == "brs2024":
        title = "Pertumbuhan Ekonomi Kabupaten Kendal Tahun 2024"
        date = "2025-02-28"
        abstract = " ".join(html.unescape(re.sub("<[^>]+>", " ", json.loads(raw)["abstract_html"])).split())
        values = re.search(
            r"tahun 2024 atas dasar harga berlaku mencapai Rp ([.\d]+,\d+) miliar dan atas dasar harga konstan 2010 mencapai Rp ([.\d]+,\d+) miliar",
            abstract,
        )
        if not values:
            raise ValueError("unit/periode BRS 2024 berubah")
        for code, basis, v in zip(["pdrb_adhb", "pdrb_adhk"], ["ADHB", "ADHK 2010"], values.groups()):
            put(
                code,
                2024,
                v,
                "miliar rupiah",
                "Total",
                "BRS 28 Februari 2025; Abstraksi",
                basis,
                revision="rilis awal",
            )
    elif key in PDFS:
        title = PDFS[key][1]
        parse_pdf(key, raw, put)
    else:
        code, year_text = key.rsplit("-", 1)
        year = int(year_text)
        _, phrase, unit, basis = TABLES[code]
        tab = json.loads(raw)["data"][1]
        title = tab["judul_tabel"]
        date = (tab.get("table_updated") or tab["table_created"])[:10]
        if int(tab["tahun_data"]) != year or phrase.casefold() not in title.casefold():
            raise ValueError(f"periode/judul tidak sesuai: {title}")
        scoped = code.startswith("sektor")
        if scoped and (
            "Kabupaten Kendal" not in title or tab["wilayah"] != "Kendal" or unit not in title.lower()
        ):
            raise ValueError("wilayah/satuan tabel berubah")
        for i, r in enumerate(tab["data"]):
            label = r["label_raw"].strip()
            if not scoped and label != "Kendal":
                continue
            if not isinstance(r["variables"], dict) or len(r["variables"]) != 1:
                raise ValueError("kolom tabel berubah")
            col, cell = next(iter(r["variables"].items()))
            if not cell.get("value_raw") or cell["value_raw"] in ["...", "–", "NA"]:
                continue
            total = scoped and "Produk Domestik" in label
            ind = (
                {"sektor_adhk": "pdrb_adhk", "sektor_adhb": "pdrb_adhb", "sektor_laju": "pertumbuhan"}[code]
                if total
                else code
            )
            method = (
                "" if scoped else "Susenas; persentase rumah tangga menurut definisi kelayakan edisi sumber"
            )
            put(
                ind,
                year,
                cell["value_raw"],
                unit,
                label if scoped and not total else "Total",
                f"data[1].data[{i}].variables.{col}; {label}",
                basis,
                method,
                revision=cell.get("value_code") or "",
            )
        if scoped and len(observations) != 18 or not scoped and len(observations) != 1:
            raise ValueError("jumlah sel untuk wilayah berubah")
        if code in ["sektor_adhk", "sektor_adhb"]:
            total = sum(Decimal(r["value"]) for r in observations if r["indicator"] == code)
            reported = next(Decimal(r["value"]) for r in observations if r["indicator"] != code)
            if abs(total - reported) > Decimal(".09"):
                raise ValueError("jumlah sektor tidak cocok dengan total")
    if key == "dda":
        industry = next(
            r for r in observations if r["indicator"] == "pekerja_sektor" and r["dimension"] == "C"
        )
        put(
            "industri",
            2025,
            industry["raw_value"],
            "jiwa",
            "Industri pengolahan; penduduk bekerja",
            industry["pointer"],
            method="Sakernas Agustus; penduduk bekerja usia 15+",
        )
    producer = "; ".join(sorted({r["producer"] for r in observations}))
    src = dict(
        source_id=key,
        title=title,
        publisher="BPS Provinsi Jawa Tengah" if url.startswith(JATENG) else "BPS Kabupaten Kendal",
        producer=producer,
        url=url,
        table=key,
        edition=date,
        release_date=date,
        access_time=access,
        raw_file=f"raw/{key}." + ("pdf" if key in PDFS else "json"),
        sha256=digest(raw),
        status="terisi",
        portal_release=(portal or {}).get("Rilis", date),
        portal_revision=(portal or {}).get("Revisi", ""),
        vintage_rule=vintage_rule,
    )
    return src, observations


def archived_raw(folder, key, url):
    # Reuse only a complete previously published package with a matching URL and two
    # independently recorded raw checksums. Reparse it with the current schema.
    for manifest in sorted(
        folder.parent.glob("*/manifest.json"), key=lambda p: p.stat().st_mtime, reverse=True
    ):
        base = manifest.parent
        if base == folder:
            continue
        try:
            meta = json.loads(manifest.read_bytes())
            if meta.get("format") != "opini.bps.v1" or meta.get("region_code") != "3324":
                continue
            listing = (base / "sumber.csv").read_bytes()
            if digest(listing) != meta["files"]["sumber.csv"]:
                continue
            matches = [
                r
                for r in csv.DictReader(io.StringIO(listing.decode("utf8")))
                if r["source_id"] == key and r["url"] == url
            ]
            if len(matches) != 1:
                continue
            source = matches[0]
            ext = "pdf" if key in PDFS else "json"
            path = f"raw/{key}.{ext}"
            if source["raw_file"] != path:
                continue
            data = (base / path).read_bytes()
            if digest(data) != source["sha256"] or digest(data) != meta["files"][path]:
                continue
            if key in PDFS:
                side = f"raw/{key}.portal.json"
                blob = (base / side).read_bytes()
                if digest(blob) != meta["files"][side]:
                    continue
                data = (data, json.loads(blob)["table_rows"])
            return data, source["access_time"], base.name
        except (OSError, KeyError, ValueError):
            continue
    return None


def resume_page(folder, key, url, fetch, parse):
    mark = folder / ".pages" / (key + ".json")
    rawpath = folder / "raw" / (key + (".pdf" if key in PDFS else ".json"))
    if mark.is_file():
        state = json.loads(mark.read_bytes())
        if (
            rawpath.exists()
            and digest(rawpath.read_bytes()) == state["source"]["sha256"]
            and state.get("page_checksum") == digest(packed(state["rows"]))
        ):
            return state
    acquired = datetime.now(timezone(timedelta(hours=7))).isoformat()
    mode = "langsung"
    archive_job = ""
    live_error = ""
    try:
        result = fetch(key, url)
    except (OSError, ValueError, subprocess.TimeoutExpired) as exc:
        saved = archived_raw(folder, key, url)
        if saved is None:
            raise
        result, acquired, archive_job = saved
        mode = "arsip terverifikasi"
        live_error = str(exc)
    data, portal = result if isinstance(result, tuple) else (result, None)
    atomic(rawpath, data)
    args = [key, url, data, acquired]
    if portal:
        atomic(
            rawpath.with_suffix(".portal.json"),
            packed({"url": url, "table_rows": portal, "pdf_sha256": digest(data)}),
        )
        args.append(portal)
    src, rows = parse(*args)
    src.update(retrieval=mode, archive_job=archive_job, live_error=live_error)
    state = {"source": src, "rows": rows, "page_checksum": digest(packed(rows))}
    atomic(mark, packed(state))
    return state


def collect_pages(pages, load):
    observations = {}
    sources = []
    for key, url in pages:
        state = load(key, url)
        sources.append(state["source"])
        for row in state["rows"]:
            ident = (row["observation_id"], row["source_id"])
            if ident in observations and observations[ident] != row:
                raise ValueError(f"konflik identitas {ident}")
            observations[ident] = row
    return sources, sorted(
        observations.values(), key=lambda r: (r["indicator"], r["year"], r["dimension"], r["source_id"])
    )


def run(root, job):
    folder = root / str(job)
    folder.mkdir(parents=True, exist_ok=True)
    manifest = folder / "manifest.json"
    if manifest.exists():
        return manifest
    issues = []

    def load(key, url):
        try:
            return resume_page(folder, key, url, source_bytes, collect_item)
        except (OSError, ValueError, KeyError, StopIteration, subprocess.TimeoutExpired) as exc:
            status = (
                "gagal akses" if isinstance(exc, (OSError, subprocess.TimeoutExpired)) else "perlu verifikasi"
            )
            issues.append({"source": key, "url": url, "status": status, "detail": str(exc)})
            return {"source": None, "rows": []}

    sources, rows = collect_pages(source_plan(), load)
    sources = [s for s in sources if s]
    if not any(r["indicator"] in ("pdrb_adhk", "komponen_adhk") and r["dimension"] == "Total" for r in rows):
        raise ValueError("tidak ada total PDRB ADHK terverifikasi")
    ages = [r for r in rows if r["indicator"] == "umur_kelamin" and r["dimension"].endswith(" | Total")]
    if len(ages) == 16:
        dep = [
            r
            for r in ages
            if int(r["dimension"].split("–")[0].split("+")[0]) < 15
            or int(r["dimension"].split("–")[0].split("+")[0]) >= 65
        ]
        num = sum(Decimal(r["value"]) for r in dep)
        den = sum(Decimal(r["value"]) for r in ages if r not in dep)
        if den > 0:
            r = ages[0].copy()
            r.update(
                indicator="ketergantungan",
                indicator_name="Rasio ketergantungan penduduk",
                dimension="Total",
                origin="hitungan_peneliti",
                raw_value="",
                value=str((100 * num / den).quantize(Decimal(".0001"))),
                unit="per 100 penduduk 15–64",
                method=f"100 × {num}/{den}; proyeksi interim 2020–2025",
                pointer="PDF 109; tabel 3.1.2; input " + ",".join(a["observation_id"] for a in ages),
                observation_id=digest(packed(["3324", "ketergantungan", "2025", "proyeksi interim"])),
            )
            rows.append(r)
    counts = Counter((r["indicator"], r["year"]) for r in rows)
    coverage = []
    for group, codes in GROUPS.items():
        for code in codes.split():
            for year in YEARS:
                n = counts[(code, year)]
                st = "terisi" if n else "belum ditemukan setelah penelusuran"
                reason = "" if n else "Belum ada sel terverifikasi dalam tabel/edisi yang diperiksa."
                if n and code in [
                    "umur_kelamin",
                    "belanja",
                    "transportasi_penumpang",
                    "pendapatan",
                    "luas_panen",
                    "produksi_pertanian",
                ]:
                    st = "terisi sebagian"
                    reason = "Sebagian rincian tabel atau moda tersedia."
                if n and code in ["uhh", "hls", "rls", "pengeluaran_disesuaikan"]:
                    st = "perlu verifikasi"
                    reason = "IPM tabel 4.4.5 berbeda dari statistik kunci dan tabel 13.4."
                if code in ["ihk", "inflasi"] and year >= 2024:
                    st = "tidak tersedia menurut keterangan sumber"
                    reason = "Kendal di luar sembilan kabupaten/kota SBH Jawa Tengah (BPS, IHK dan Inflasi Provinsi Jawa Tengah 2025)."
                for issue in issues:
                    issue_source = issue["source"]
                    dynamic = DYNAMIC.get(issue_source)
                    same_dynamic = (
                        dynamic is not None
                        and issue_source.removesuffix("_tabel2") == code
                        and year in dynamic[3]
                    )
                    if not n and (issue_source == f"{code}-{year}" or same_dynamic):
                        st = issue["status"]
                        reason = issue["detail"]
                coverage.append(
                    dict(group=group, indicator=code, year=year, count=n, status=st, reason=reason)
                )
    write_csv(folder / "observasi.csv", rows)
    write_csv(folder / "sumber.csv", sources)
    write_csv(folder / "cakupan.csv", coverage)
    examples = {}
    for c in coverage:
        if c["count"] and c["group"] not in examples:
            examples[c["group"]] = next(
                r for r in rows if r["indicator"] == c["indicator"] and r["year"] == c["year"]
            )
    report = [
        f"# Koleksi BPS Kabupaten Kendal 2021–2025",
        f"Job River Opini {job}. {len(rows)} observasi, {len(sources)} sumber. Lihat cakupan.csv untuk status tiap indikator dan tahun.",
        "",
        "## Telusur sel per kelompok",
        "",
    ]
    for g, r in examples.items():
        report.append(
            f"- {g} — {r['indicator']} {r['year']} = {r['value']} {r['unit']}, {r['source_id']}, {r['pointer']}."
        )
    archived = [source for source in sources if source.get("retrieval") == "arsip terverifikasi"]
    if archived:
        report += [
            "",
            "## Penggunaan arsip terverifikasi",
            "",
            *(f"- {s['source_id']}: salinan job {s['archive_job']}; {s['live_error']}." for s in archived),
        ]
    report += [
        "",
        "## Pemeriksaan",
        "",
        "Total produksi ADHB/ADHK direkonsiliasi terhadap 17 sektor dengan toleransi 0,09 miliar per tabel. Angka sementara ditandai * atau ** sesuai edisi.",
        "PDF memakai lapisan teks asli. Nilai 42.96 pada perempuan usia 35–39 di tabel 3.1.2 diabaikan karena format ribuan ambigu. Komponen IPM tabel 4.4.5 memerlukan konfirmasi karena konflik dengan statistik kunci.",
        "Rasio ketergantungan berasal dari 16 jumlah kelompok umur pada tabel 3.1.2. Kota acuan IKK berubah, sehingga nilai antaredisi tidak langsung sebanding.",
        "Rujukan cakupan IHK 2025: https://jateng.bps.go.id/id/publication/2026/03/17/6921f9f21755b425e4a14628/indeks-harga-konsumen-dan-inflasi-provinsi-jawa-tengah-2022-100-2025.html",
        "",
        "## Masalah akses atau parsing",
        "",
        *(f"- {e['source']}: {e['status']}; {e['detail']}" for e in issues),
    ]
    atomic(folder / "laporan.md", "\n".join(report).encode())
    files = {
        name: digest((folder / name).read_bytes())
        for name in [
            "observasi.csv",
            "sumber.csv",
            "cakupan.csv",
            "laporan.md",
            *[s["raw_file"] for s in sources],
            *[
                str(p.relative_to(folder)).replace(chr(92), "/")
                for p in sorted((folder / "raw").glob("*.portal.json"))
            ],
        ]
    }
    editions = [(s["source_id"], s["edition"], s["url"]) for s in sources]
    snapshot = digest(packed([files["observasi.csv"], files["cakupan.csv"], editions]))
    atomic(
        manifest,
        packed(
            {
                "format": "opini.bps.v1",
                "job_id": str(job),
                "snapshot_id": "bps-" + snapshot,
                "region_code": "3324",
                "region_name": "Kabupaten Kendal",
                "period": [2021, 2025],
                "observations": len(rows),
                "files": files,
                "issues": issues,
                "archived_sources": [s["source_id"] for s in archived],
                "status": "parsial" if any(c["status"] != "terisi" for c in coverage) else "selesai",
            }
        ),
    )
    return manifest


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("--output", type=Path, required=True)
    p.add_argument("--job", type=int, required=True)
    args = p.parse_args()
    print(json.dumps({"manifest": str(run(args.output, args.job))}))
