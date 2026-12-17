"""Contract checks for the isolated stop-budget replay."""
import unittest
from decimal import Decimal
from pathlib import Path
from tempfile import TemporaryDirectory

from .structural_risk import apply_replay_cap, lot_cap


class StructuralRiskTest(unittest.TestCase):
    def test_risk_budget_floors_to_whole_lots(self):
        equity, fraction = Decimal("978836.3935"), Decimal("0.008")
        for lot, expected in [(1, 38), (10, 3), (100, 0)]:
            with self.subTest(lot=lot):
                n = lot_cap(equity, fraction, '474.80', '270.60', lot)
                self.assertEqual(n, expected)
                loss = Decimal("204.20") * lot
                self.assertLessEqual(n * loss, equity * fraction)
                self.assertGreater((n + 1) * loss, equity * fraction)

    def test_exact_boundary_and_adverse_fill(self):
        self.assertEqual(lot_cap(10000, .008, 100, 92, 10), 1)
        self.assertEqual(lot_cap(10000, .008, '100.01', 92, 10), 0)
        self.assertEqual(lot_cap(10000, 1, '100.10', '100.00', 1), 100000)

    def test_reject_invalid_bound(self):
        for index, bad in enumerate(((0, -1, 'NaN'), (0, -1, 1.01, 'Infinity'),
                                     (99, 98, 'NaN'), (0, -1, 100, 101), (0, -1, True, 1.5))):
            for value in bad:
                with self.subTest(index=index, value=value):
                    args = [10000, .008, 100, 99, 1]
                    args[index] = value
                    with self.assertRaises(ValueError):
                        lot_cap(*args)

    def test_refuse_worktree_and_symlink(self):
        tree = Path(__file__).resolve().parents[2]
        with TemporaryDirectory() as area:
            link = Path(area) / 'project'
            link.symlink_to(tree, target_is_directory=True)
            for folder in [tree, link, Path(area)]:
                with self.assertRaisesRegex(ValueError, "isolated replay build"):
                    apply_replay_cap(folder, .008)

    def test_missing_configuration_and_source_drift(self):
        with TemporaryDirectory() as area:
            src = Path(area)
            for invalid in [0, -1, 1.2, None, True, float("nan"), float("inf")]:
                with self.assertRaisesRegex(ValueError, "risk fraction"):
                    apply_replay_cap(src, invalid)
            build = src / "tools/formula_search/build.sh"
            build.parent.mkdir(parents=True)
            build.touch()
            file = src / "internal/formulamarket/minute_screen.go"
            file.parent.mkdir(parents=True)
            file.write_text("package formulamarket\n")
            with self.assertRaisesRegex(ValueError, "Unexpected simulator source"):
                apply_replay_cap(src, .008)
            self.assertEqual(file.read_text(), "package formulamarket\n")


if __name__ == '__main__':
    unittest.main()
