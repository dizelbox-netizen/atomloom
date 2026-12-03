"""Declared units are distinct from provider authentication or trading approval."""
import hashlib
import tempfile
import os
import unittest
from pathlib import Path

from data_loader import AUDITED_RESEARCH_M15_CONTRACT, COMPLETE_M15_CONTRACT, ISS_RECONCILED_M15_CONTRACT, DataLoader


def declared(body: bytes) -> bytes:
    return (b"# tradertip-declared-shares-csv-v1 sha256="
            + hashlib.sha256(body).hexdigest().encode() + b"\n" + body)


class CSVContractTests(unittest.TestCase):
    def test_audited_research_csv_never_has_native_share_admission(self):
        body = (b"date,open,high,low,close,volume\n"
                b"2024-02-05T10:15:00+03:00,100,102,99,101,1500\n")
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "A.csv"
            data = declared(body).replace(b"declared-shares-csv-v1", b"audited-history-m15-research-v1", 1)
            path.write_bytes(data)
            with self.assertRaisesRegex(ValueError, "declared share-volume"):
                DataLoader.load_csv(path)
            frame = DataLoader.load_csv(path, allow_audited_research=True)
            self.assertEqual(frame.attrs["source_contract"], AUDITED_RESEARCH_M15_CONTRACT)
            self.assertEqual(frame.attrs["volume_unit"], "historical_observed_counts")
            self.assertFalse(frame.attrs["source_independently_attested"])
            path.write_bytes(data.replace(b",1500\n", b",2000\n"))
            with self.assertRaisesRegex(ValueError, "checksum"):
                DataLoader.load_csv(path, allow_audited_research=True)

    def test_complete_contract_requires_m15_grid(self):
        body = (b"date,open,high,low,close,volume\n"
                b"2024-02-05T10:15:00+03:00,100,102,99,101,1500\n")
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "A.csv"
            path.write_bytes(declared(body).replace(b"declared-shares-csv-v1", b"complete-m15-shares-csv-v2", 1))
            self.assertEqual(DataLoader.load_csv(path).attrs["source_contract"], COMPLETE_M15_CONTRACT)
            invalid = body.replace(b"10:15:00", b"10:01:00")
            path.write_bytes(declared(invalid).replace(b"declared-shares-csv-v1", b"complete-m15-shares-csv-v2", 1))
            with self.assertRaisesRegex(ValueError, "15-minute grid"):
                DataLoader.load_csv(path)

    def test_reconciled_history_uses_a_distinct_contract_and_checks_the_grid(self):
        body = (b"date,open,high,low,close,volume\n"
                b"2024-02-05T10:15:00+03:00,100,102,99,101,1500\n")
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "A.csv"
            prelude = b"iss-daily-reconciled-m15-v1"
            path.write_bytes(declared(body).replace(b"declared-shares-csv-v1", prelude, 1))
            frame = DataLoader.load_csv(path)
            self.assertEqual(frame.attrs["source_contract"], ISS_RECONCILED_M15_CONTRACT)
            self.assertEqual(frame.attrs["volume_unit"], "shares")
            invalid = body.replace(b"10:15:00", b"10:01:00")
            path.write_bytes(declared(invalid).replace(b"declared-shares-csv-v1", prelude, 1))
            with self.assertRaisesRegex(ValueError, "15-minute grid"):
                DataLoader.load_csv(path)

    def test_known_shares_and_exact_scientific_count(self):
        body = (b"date,open,high,low,close,volume\n"
                b"2024-02-05T10:00:00+03:00,100.123456789,102,99,101,2e+06\n")
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "A.csv"
            path.write_bytes(declared(body))
            frame = DataLoader.load_csv(str(path))
            self.assertEqual(int(frame.volume.iloc[0]), 2000000)
            self.assertEqual(float(frame.open.iloc[0]), 100.123456789)
            self.assertFalse(frame.attrs["source_independently_attested"])
            self.assertEqual(frame.attrs["body_sha256"], hashlib.sha256(body).hexdigest())
            if output := os.environ.get("TRADERTIP_CSV_CONTRACT_EXPORT"):
                target = Path(output)
                target.mkdir(parents=True, exist_ok=True)
                (target / "python.csv").write_bytes(declared(body))

    def test_actual_go_writer_bytes(self):
        path = os.environ.get("TRADERTIP_GO_CSV_FIXTURE")
        if not path:
            self.skipTest("explicit actual Go writer fixture required")
        frame = DataLoader.load_csv(path)
        self.assertEqual(len(frame), 1)
        self.assertEqual(float(frame.open.iloc[0]), 100.123456789)
        self.assertEqual(int(frame.volume.iloc[0]), 2000000)

    def test_invalid_even_with_matching_checksum(self):
        base = (b"date,open,high,low,close,volume\n"
                b"2024-02-05T10:00:00+03:00,100,102,99,101,10\n")
        bad = [base.replace(b",10\n", b",10.5\n"),
               base.replace(b",10\n", b",9007199254740993\n"),
               base.replace(b",100,", b",broken,"),
               base.replace(b",102,", b",98,"),
               base.replace(b"10:00:00", b"10:00:30"),
               base.replace(b"+03:00", b""),
               base.replace(b"+03:00", b"+24:00"),
               base + base.split(b"\n")[1] + b"\n",
               base.rstrip(b"\n"), base + b"bad suffix\n"]
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "A.csv"
            for i, body in enumerate(bad):
                with self.subTest(case=i):
                    path.write_bytes(declared(body))
                    with self.assertRaises((ValueError, TypeError)):
                        DataLoader.load_csv(str(path))

    def test_unknown_or_mutated_contract(self):
        body = (b"date,open,high,low,close,volume\n"
                b"2024-02-05T10:00:00Z,100,102,99,101,10\n")
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "A.csv"
            for raw in [body, declared(body).replace(b"sha256=", b"SHA256="),
                        declared(body).replace(b",10\n", b",11\n")]:
                path.write_bytes(raw)
                with self.assertRaises(ValueError):
                    DataLoader.load_csv(str(path))


if __name__ == "__main__":
    unittest.main()
