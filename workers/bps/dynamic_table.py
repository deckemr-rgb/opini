"""Read the public BPS year selector and preserve the visible table cells and notes."""

import os
import re

MONTHS = "Januari Februari Maret April Mei Juni Juli Agustus September Oktober November Desember".split()


def capture(url, years, label):
    from playwright.sync_api import sync_playwright, Error

    try:
        with sync_playwright() as playwright:
            options = {"headless": True}
            if os.name == "nt":
                options["channel"] = "msedge"
            browser = playwright.chromium.launch(**options)
            page = browser.new_page()
            page.set_default_timeout(9000)
            page.goto(url, wait_until="domcontentloaded", timeout=25000)
            table = page.locator("table").filter(has_text="3324 Kabupaten Kendal").first
            table.wait_for()
            page.keyboard.press("Escape")
            selector = page.get_by_role("combobox").first
            result = []
            for yy in years:
                year = str(yy)
                if not table.locator("thead").get_by_text(year, exact=True).count():
                    selector.focus()
                    selector.fill(year)
                    with page.expect_response(
                        lambda r: r.request.method == "POST" and "/statistics-table/" in r.url
                    ) as changed:
                        selector.press("Enter")
                    changed.value.finished()
                table.locator("thead").get_by_text(year, exact=True).wait_for()
                stable_row = table.get_by_text("3324 Kabupaten Kendal", exact=True).locator("..")
                stable_row.locator("td").nth(1).filter(has_text=re.compile(r"\d")).wait_for(timeout=8000)
                header = table.locator("thead").inner_text()
                if label.casefold() not in header.casefold():
                    raise ValueError("judul tabel atau indikator berbeda")
                matches = table.locator("tr").filter(
                    has=page.get_by_text("3324 Kabupaten Kendal", exact=True)
                )
                cells = matches.locator("td").all_text_contents()
                if len(cells) != 2:
                    raise ValueError("baris Kendal atau dimensi berubah")
                text = page.locator("body").inner_text()
                m = re.search(r"Terakhir Diperbarui\s*:\s*(\d+) (\w+) (\d{4})", text)
                if not m:
                    raise ValueError("edisi tabel tidak diketahui")
                date = f"{m[3]}-{MONTHS.index(m[2]) + 1:02}-{int(m[1]):02}"
                result.append(
                    dict(
                        year=yy,
                        header=header,
                        release_date=date,
                        table_rows=table.locator("tbody tr").evaluate_all(
                            "(rows)=>rows.map(r=>Array.from(r.cells,c=>c.innerText))"
                        ),
                        note=text.split("Keterangan Data :")[-1].split("Tabel Terkait")[0][:1200]
                        if "Keterangan Data :" in text
                        else "",
                    )
                )
            browser.close()
            return result
    except Error as exc:
        raise OSError("Tabel dinamis BPS tidak dapat dibaca melalui pilihan tahun.") from exc
