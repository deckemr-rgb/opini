"""Regression coverage for Opini page persistence and canonical observation identity."""

import tempfile
import unittest
from pathlib import Path
from collector import collect_pages, resume_page, digest


class PageRetryTests(unittest.TestCase):
    def test_two_pages_retry_overlap_and_empty_terminal(self):
        plan = [("a", "first"), ("b", "second"), ("end", "empty")]
        calls = []
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)

            def fetch(key, url):
                calls.append(key)
                if key == "b" and calls.count(key) == 1:
                    raise OSError("temporary")
                return {"a": b"1,2", "b": b"2,3", "end": b""}[key]

            def parse(key, url, data, access):
                rows = [
                    {
                        "observation_id": s,
                        "source_id": "table",
                        "indicator": "ipm",
                        "year": 2025,
                        "dimension": "Total",
                        "value": s,
                    }
                    for s in data.decode().split(",")
                    if s
                ]
                return {"sha256": digest(data)}, rows

            def page(key, url):
                return resume_page(root, key, url, fetch, parse)

            with self.assertRaises(OSError):
                collect_pages(plan, page)
            _, data = collect_pages(plan, page)
            _, replay = collect_pages(plan, page)
            self.assertEqual(calls, ["a", "b", "b", "end"])
            self.assertEqual([r["observation_id"] for r in data], ["1", "2", "3"])
            self.assertEqual(data, replay)

    def test_conflicting_duplicate_rejected(self):
        def page(k, u):
            return {"source": {}, "rows": [dict(observation_id="1", source_id="one", value=u)]}

        with self.assertRaisesRegex(ValueError, "konflik"):
            collect_pages([("a", "1"), ("b", "2")], page)


if __name__ == "__main__":
    unittest.main()
