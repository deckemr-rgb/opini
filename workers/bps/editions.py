"""Reviewed cell geometry for native-text BPS editions. Coordinates are PDF points."""

from decimal import Decimal
import re
import pymupdf

YEARS = range(2021, 2026)
GROUPS = {
    "Ukuran ekonomi": "pdrb_adhb pdrb_adhk pdrb_pc_adhb pdrb_pc_adhk pertumbuhan",
    "Struktur produksi": "sektor_adhb sektor_adhk sektor_pangsa sektor_laju",
    "Struktur pengeluaran": "komponen_adhb komponen_adhk",
    "Penduduk": "penduduk penduduk_laju kepadatan umur_kelamin ketergantungan",
    "Pasar kerja": "usia_kerja angkatan_kerja bekerja penganggur tpak tpt pekerja_sektor pekerja_status",
    "Kemiskinan": "penduduk_miskin persen_miskin garis_miskin p1 p2",
    "Konsumsi dan ketimpangan": "pengeluaran pangsa_makanan gini",
    "Pembangunan manusia": "ipm uhh hls rls pengeluaran_disesuaikan",
    "Harga": "ihk inflasi ikk",
    "Kegiatan ekonomi daerah": "luas_panen produksi_pertanian industri perdagangan kunjungan transportasi_penumpang transportasi_barang",
    "Keuangan daerah": "pendapatan belanja",
    "Layanan dasar": "air_layak sanitasi_layak",
}
NUM = re.compile(r"-?(?:\d{1,3}(?:\.\d{3})+|\d+)(?:,\d+)?")
SECTORS = "A B C D E F G H I J K L M,N O P Q R,S,T,U".split()
EXP = [
    "Konsumsi rumah tangga",
    "Konsumsi LNPRT",
    "Konsumsi pemerintah",
    "PMTB",
    "Perubahan inventori",
    "Net ekspor",
    "Total",
]


def numeric(raw):
    if not NUM.fullmatch(raw):
        raise ValueError(f"format angka perlu verifikasi: {raw!r}")
    return Decimal(raw.replace(".", "").replace(",", "."))


def row(page, y, xmin, count):
    cells = sorted(
        (w[0], w[4])
        for w in page.get_text("words")
        if abs(w[1] - y) < 2.3 and w[0] >= xmin and NUM.fullmatch(w[4])
    )
    if len(cells) != count:
        raise ValueError(f"PDF hal {page.number + 1}, y={y}: {len(cells)} sel, diharapkan {count}")
    return [v for x, v in cells]


def parse_pdf(key, binary, put):
    with pymupdf.open(stream=binary, filetype="pdf") as doc:
        if key == "ikk":
            if "Kota Surabaya" not in doc[24].get_text():
                raise ValueError("acuan IKK bergeser")
            for pg, year, ref in [(33, 2025, "Surabaya"), (39, 2024, "Banjarmasin"), (41, 2023, "Makassar")]:
                s = " ".join(doc[pg - 1].get_text().split())
                match = re.search(r"3324 Kab Kendal (\d+,\d+)", s)
                if str(year) not in s or not match:
                    raise ValueError("baris IKK Kendal tidak ada")
                put("ikk", year, match[1], "indeks", f"acuan {ref}=100", f"PDF {pg}; baris 3324")
            return

        def series(pg, table, y, x, code, years, unit, dim="Total", basis="", method="", producer="BPS"):
            page = doc[pg - 1]
            if table not in page.get_text():
                raise ValueError(f"PDF {pg}: penunjuk {table} berubah")
            vals = row(page, y, x, len(years))
            for i, (yy, v) in enumerate(zip(years, vals)):
                put(
                    code,
                    yy,
                    v,
                    unit,
                    dim,
                    f"PDF {pg}; tabel {table}; y={y}; kolom data {i + 1}",
                    basis,
                    method,
                    producer,
                )

        if key == "exp":
            for pg, code, basis in [(87, "komponen_adhb", "ADHB"), (88, "komponen_adhk", "ADHK 2010")]:
                for y, dim in zip([160, 183, 206, 229, 252, 267, 283], EXP):
                    series(pg, "Lampiran", y, 255, code, YEARS, "miliar rupiah", dim, basis)
            for y, code, basis in [(644, "pdrb_pc_adhb", "ADHB"), (667, "pdrb_pc_adhk", "ADHK 2010")]:
                series(73, "4.1", y, 230, code, YEARS, "ribu rupiah/kapita", basis=basis)
            series(
                73,
                "4.1",
                724,
                230,
                "penduduk",
                YEARS,
                "ribu jiwa",
                method="penyebut PDRB per kapita; pembulatan 0,01 ribu",
            )
            series(
                73,
                "4.1",
                748,
                230,
                "penduduk_laju",
                YEARS,
                "persen",
                method="pertumbuhan tahunan penyebut PDRB",
            )
            return
        for pg, table, y, code, unit in [
            (52, "TPAK", 179, "tpak", "persen"),
            (52, "TPT", 200, "tpt", "persen"),
        ]:
            series(pg, table, y, 277, code, [2023, 2024, 2025], unit, method="Sakernas Agustus; usia 15+")
        for year in YEARS:
            p = doc[218]

            def by_year(pg, xmin, count):
                page = doc[pg - 1]
                yr = next(
                    w
                    for w in page.get_text("words")
                    if w[4] == str(year) and 50 < w[0] < 110 and 170 < w[1] < 375
                )
                return row(page, yr[1], xmin, count)

            for code, val, unit in zip(
                ["garis_miskin", "penduduk_miskin", "persen_miskin"],
                by_year(219, 135, 3),
                ["rupiah/kapita/bulan", "ribu jiwa", "persen"],
            ):
                put(
                    code, year, val, unit, "Total", f"PDF 219; tabel 4.4.1; baris {year}", "", "Susenas Maret"
                )
            for code, val in zip(["p1", "p2"], by_year(220, 130, 2)):
                put(
                    code,
                    year,
                    val,
                    "indeks",
                    "Total",
                    f"PDF 220; tabel 4.4.2; baris {year}",
                    "",
                    "Susenas Maret",
                )
        for y, code in [(226, "angkatan_kerja"), (246, "bekerja"), (265, "penganggur"), (370, "usia_kerja")]:
            vals = row(doc[112], y, 190, 3)
            for dim, val in zip(["Laki-laki", "Perempuan", "Total"], vals):
                put(
                    code,
                    2025,
                    val,
                    "jiwa",
                    dim,
                    f"PDF 113; tabel 3.2.1; y={y}",
                    "",
                    "Sakernas Agustus; usia 15+",
                )
        for dim, y in zip(
            [
                "Berusaha sendiri",
                "Berusaha dibantu buruh tidak tetap",
                "Berusaha dibantu buruh tetap",
                "Buruh/karyawan/pegawai",
                "Pekerja bebas",
                "Pekerja keluarga/tidak dibayar",
            ],
            [206, 234, 262, 291, 319, 348],
        ):
            for sex, v in zip(["Laki-laki", "Perempuan", "Total"], row(doc[115], y, 200, 3)):
                put(
                    "pekerja_status",
                    2025,
                    v,
                    "jiwa",
                    f"{dim} | {sex}",
                    f"PDF 116; tabel 3.2.3; y={y}",
                    "",
                    "Sakernas Agustus; usia 15+",
                )
        for idx, (pg, y) in enumerate(
            [(126, a) for a in [256, 277, 299, 320, 351, 382, 412, 443, 465]]
            + [(127, a) for a in [253, 274, 296, 317, 348, 379, 400, 426]]
        ):
            series(
                pg,
                "3.2.7",
                y,
                340,
                "pekerja_sektor",
                [2025],
                "jiwa",
                SECTORS[idx],
                method="Sakernas Agustus; usia 15+",
            )
        series(108, "3.1.1", 477, 280, "kepadatan", [2025], "jiwa/km²", method="proyeksi interim 2020–2025")
        for idx, y in enumerate(
            [168, 182, 196, 210, 224, 238, 253, 267, 281, 295, 309, 324, 338, 352, 366, 380]
        ):
            age = f"{idx * 5}–{idx * 5 + 4}" if idx < 15 else "75+"
            for sex, x in [("Laki-laki", 157), ("Perempuan", 235), ("Total", 306)]:
                vs = [w[4] for w in doc[108].get_text("words") if x <= w[0] < x + 45 and abs(w[1] - y) < 2.3]
                if len(vs) == 1 and NUM.fullmatch(vs[0]):
                    put(
                        "umur_kelamin",
                        2025,
                        vs[0],
                        "jiwa",
                        age + " | " + sex,
                        f"PDF 109; tabel 3.1.2; y={y}",
                        "",
                        "proyeksi interim 2020–2025",
                    )
        for pg, table, code, items in [
            (
                93,
                "2.4.1",
                "pendapatan",
                [
                    (174, "PAD"),
                    (188, "Pajak daerah"),
                    (202, "Retribusi daerah"),
                    (216, "Hasil perusahaan milik daerah"),
                    (261, "Lain-lain PAD"),
                    (275, "Dana perimbangan"),
                    (289, "Bagi hasil pajak"),
                    (304, "Bagi hasil bukan pajak"),
                    (508, "Total"),
                ],
            ),
            (
                94,
                "2.4.2",
                "belanja",
                [
                    (155, "Belanja tidak langsung"),
                    (169, "Belanja pegawai"),
                    (183, "Belanja bunga"),
                    (198, "Belanja subsidi"),
                    (212, "Belanja hibah"),
                    (226, "Belanja modal"),
                    (387, "Belanja tidak terduga"),
                    (421, "Belanja transfer"),
                    (483, "Total"),
                ],
            ),
        ]:
            for y, dim in items:
                series(
                    pg,
                    table,
                    y,
                    210,
                    code,
                    [2024, 2025],
                    "ribu rupiah",
                    dim,
                    method="realisasi APBD",
                    producer="BPKAD Kabupaten Kendal",
                )
        for yy, y in zip(YEARS, [214, 243, 271, 299, 328]):
            for dim, val in zip(["Mancanegara", "Domestik", "Total"], row(doc[382], y, 140, 3)):
                put(
                    "kunjungan",
                    yy,
                    val,
                    "kunjungan",
                    dim,
                    f"PDF 383; tabel 7.5; baris {yy}",
                    "",
                    "",
                    "Disporapar Kabupaten Kendal",
                )
        for year, val in zip([2024, 2025], row(doc[394], 440, 155, 4)[::2]):
            put(
                "transportasi_penumpang",
                year,
                val,
                "orang",
                "Kereta api | Stasiun Weleri",
                "PDF 395; tabel 8.1.5; baris Jumlah",
                "",
                "",
                "PT KAI Stasiun Weleri",
            )
        for y, dim in [(369, "Makanan"), (483, "Nonmakanan"), (497, "Total")]:
            series(
                422,
                "10.1",
                y,
                260,
                "pengeluaran",
                [2024, 2025],
                "rupiah/kapita/bulan",
                dim,
                method="Susenas Maret",
            )
        series(
            423,
            "10.2",
            373,
            260,
            "pangsa_makanan",
            [2024, 2025],
            "persen",
            method="Susenas Maret; pengeluaran makanan/seluruh pengeluaran",
        )
        series(
            468,
            "13.4",
            229,
            145,
            "ipm",
            YEARS,
            "indeks",
            method="IPM metode baru; tabel pembanding antar-kabupaten, baris Kendal",
        )
        for y, code in [(178, "uhh"), (206, "hls"), (234, "rls"), (271, "pengeluaran_disesuaikan")]:
            series(
                223,
                "4.4.5",
                y,
                177,
                code,
                [2022, 2023, 2024, 2025],
                "ribu rupiah/orang/tahun" if y == 271 else "tahun",
                method="tabel 4.4.5; konflik IPM dengan statistik kunci, perlu verifikasi",
            )
        for pg, ys, ss in [
            (445, [176, 210, 245, 268, 291, 347, 361, 416, 440, 474], SECTORS[:10]),
            (446, [177, 211, 225, 248, 304, 318, 352], SECTORS[10:]),
        ]:
            for y, dim in zip(ys, ss):
                series(pg, "12.3", y, 170, "sektor_pangsa", YEARS, "persen", dim, "ADHB")

        for pg, code, unit in [(284, "luas_panen", "ha"), (285, "produksi_pertanian", "kuintal")]:
            s = " ".join(doc[pg - 1].get_text().split())
            if f"({unit})" not in s or "2022–2025" not in s:
                raise ValueError("satuan/periode hortikultura berubah")
            for plant in [
                "Bawang Daun/Spring Onion",
                "Bawang Merah/Shallot",
                "Bawang Putih/Garlic",
                "Buncis/Bean",
                "Kacang Panjang/Long Beans",
                "Kangkung/Kale",
                "Kembang Kol/Cauliflower",
                "Ketimun/Cucumber",
                "Kubis/Cabbage",
                "Terung/Eggplant",
                "Tomat/Tomato",
                "Wortel/Carrot",
                "Semangka/Watermelon",
            ]:
                vals = s.split(plant, 1)[1].strip().split()[:4]
                for yr, val in zip(range(2022, 2026), vals):
                    if NUM.fullmatch(val):
                        put(
                            code,
                            yr,
                            val,
                            unit,
                            plant.split("/")[0],
                            f"PDF {pg}; tabel 5.1.{3 if pg == 284 else 4}; {plant}",
                            "",
                            "SPH–SBS",
                            "BPS",
                        )
        trade = " ".join(doc[431].get_text().split())
        m = re.search(r"Kabupaten Kendal Kendal Regency (\d+) https", trade)
        if not m:
            raise ValueError("baris jumlah pasar tradisional berubah")
        put(
            "perdagangan",
            2025,
            m[1],
            "unit pasar",
            "Pasar tradisional",
            "PDF 432; tabel 11.1; baris Kabupaten Kendal",
            "",
            "",
            "Dinas Pemberdayaan Masyarakat Desa Kabupaten Kendal",
        )
