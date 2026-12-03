from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import tempfile
from threading import Event
import unittest
from unittest.mock import patch

import pandas as pd

from data_loader import COMPLETE_M15_CONTRACT, SANDBOX_ISS_M15_CONTRACT, DataLoader
from main import main, write_prediction
from publication import publish_prediction


def prediction(at):
    return {"schema_version": "causal-v2", "execution_approval": "research_only",
            "as_of": at.isoformat(), "valid_until": (at + pd.Timedelta(minutes=30)).isoformat(),
            "direction": 0, "confidence": .6, "expected_return": 0., "position_size_hint": 0.}


class PublicationTests(unittest.TestCase):
    def test_sandbox_range_only_skips_both_ensemble_sources(self):
        with tempfile.TemporaryDirectory() as tmp:
            research = Path(tmp)
            output = research / "predictions.json"
            args = ["main.py", "--dir", str(research / "unavailable"), "--sandbox-research-dir", str(research),
                    "--out", str(output), "--follow-closed", "--sandbox-range", "--sandbox-range-only"]
            with (patch("sys.argv", args), patch("prospective_range.Candidate") as candidate,
                  patch("prospective_range.observe", return_value={"published": 1, "issues": {}}) as observe,
                  patch("main.predict_directory") as serial, patch("main.predict_closed_sources") as parallel):
                self.assertEqual(main(), 0)
                observe.assert_called_once_with(candidate.return_value, research, output.with_suffix(".sandbox.range"), set(), {})
                serial.assert_not_called()
                parallel.assert_not_called()
                observe.side_effect = OSError("range store unavailable")
                with self.assertLogs("ai2.main", "ERROR"):
                    self.assertEqual(main(), 1)
                serial.assert_not_called()
                parallel.assert_not_called()

    def test_replacing_a_prediction_retains_the_first_published_observation(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            output = root / "predictions.json"
            at = pd.Timestamp("2026-01-15 13:00", tz="Europe/Moscow")
            first = {**prediction(at), "published_at": (at + pd.Timedelta(minutes=2)).isoformat(),
                     "source_close": 70.5, "expected_return_horizon_minutes": 150}
            late = {**prediction(at), "published_at": (at + pd.Timedelta(minutes=30)).isoformat()}
            output.write_text(json.dumps({"generated_at": late["published_at"], "timeframe": "15min", "horizon": 10,
                                          "tickers": {"A": first, "B": late}}))
            newer = at + pd.Timedelta(minutes=15)
            self.assertTrue(publish_prediction(output, "15min", 10, "A", prediction(newer), merge=True))
            archived = root / "predictions.history" / "2026-01-15" / "A" / "1300.json"
            self.assertEqual(json.loads(archived.read_bytes()), {"ticker": "A", "record": first})
            self.assertFalse(publish_prediction(output, "15min", 10, "A", prediction(newer), merge=True))
            self.assertTrue(publish_prediction(output, "15min", 10, "B", prediction(newer), merge=True))
            self.assertEqual(list(root.glob("predictions.history/*/*/*.json")), [archived])

    def test_history_write_failure_keeps_the_previous_publication(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            output = root / "predictions.json"
            at = pd.Timestamp("2026-01-15 13:00", tz="Europe/Moscow")
            first = {**prediction(at), "published_at": at.isoformat()}
            output.write_text(json.dumps({"generated_at": at.isoformat(), "timeframe": "15min", "horizon": 10,
                                          "tickers": {"A": first}}))
            original = output.read_bytes()
            output.with_suffix(".history").touch()
            with self.assertRaises(FileExistsError):
                publish_prediction(output, "15min", 10, "A", prediction(at + pd.Timedelta(minutes=15)), merge=True)
            self.assertEqual(output.read_bytes(), original)

    def test_follow_closed_skips_a_published_candle_and_reports_stale_input(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            output = root / "predictions.json"
            for ticker in ("A", "B", "C"):
                (root / (ticker + ".csv")).touch()
            at = pd.Timestamp.now(tz="UTC").floor("15min")
            bars = DataLoader.generate_synthetic_data(400)
            bars.index = pd.date_range(end=at - pd.Timedelta(minutes=15), periods=400, freq="15min")
            bars.attrs["source_contract"] = COMPLETE_M15_CONTRACT
            stale = bars.iloc[:-3]
            self.assertTrue(publish_prediction(output, "15min", 10, "A", prediction(at), merge=True))
            first = json.loads(output.read_bytes())["tickers"]["A"]

            def load(path):
                return stale if Path(path).stem == "C" else bars

            args = ["main.py", "--dir", tmp, "--out", str(output), "--quick", "--follow-closed"]
            with patch("sys.argv", args), patch("main.DataLoader.load_csv", side_effect=load), \
                 patch("main.predict_ticker", return_value=prediction(at)) as fit, self.assertLogs("ai2.main", "INFO"):
                self.assertEqual(main(), 0)
            self.assertEqual([call.kwargs["ticker"] for call in fit.call_args_list], ["B"])
            result = json.loads(output.read_bytes())["tickers"]
            self.assertEqual(result["A"], first)
            self.assertEqual(set(result), {"A", "B"})
            status = json.loads(output.with_suffix(".inputs.json").read_bytes())
            self.assertEqual(status["issues"], {"C": "prediction_input_stale"})
            self.assertFalse(publish_prediction(output, "15min", 10, "C", prediction(at - pd.Timedelta(hours=1)),
                                                merge=True, require_fresh=True))

    def test_directory_publishes_before_next_model_and_continues_after_bad_csv(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            output = root / "predictions.json"
            for ticker in ("A", "B", "C"):
                (root / (ticker + ".csv")).touch()
            bars = DataLoader.generate_synthetic_data(400)
            at = pd.Timestamp.now(tz="UTC") - pd.Timedelta(minutes=5)

            def load(path):
                if Path(path).stem == "B":
                    raise ValueError("invalid CSV fixture")
                return bars

            def predict(cfg, market, ticker):
                if ticker == "C":
                    self.assertEqual(set(json.loads(output.read_bytes())["tickers"]), {"A"})
                return prediction(at)

            args = ["main.py", "--dir", tmp, "--out", str(output), "--quick"]
            with patch("sys.argv", args), patch("main.DataLoader.load_csv", side_effect=load), \
                    patch("main.predict_ticker", side_effect=predict), self.assertLogs("ai2.main", "INFO"):
                self.assertEqual(main(), 0)
            result = json.loads(output.read_bytes())
            self.assertEqual(set(result["tickers"]), {"A", "C"})
            self.assertLessEqual(pd.Timestamp(result["tickers"]["A"]["published_at"]),
                                 pd.Timestamp(result["tickers"]["C"]["published_at"]))

    def test_sandbox_research_and_complete_inputs_publish_independently(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            legacy, research = root / "complete", root / "sandbox"
            output = root / "predictions.json"
            for directory in (legacy, research):
                directory.mkdir()
                for ticker in ("FRESH", "STALE", "BROKEN"):
                    (directory / (ticker + ".csv")).touch()
            at = pd.Timestamp.now(tz="UTC").floor("15min")
            bars = DataLoader.generate_synthetic_data(400)
            bars.index = pd.date_range(end=at - pd.Timedelta(minutes=15), periods=400, freq="15min")

            def load(path):
                path = Path(path)
                frame = bars.copy()
                if path.parent == research and path.stem == "BROKEN":
                    raise ValueError("invalid research fixture")
                if path.parent == research and path.stem == "STALE":
                    frame = frame.iloc[:-3]
                frame.attrs["source_contract"] = (SANDBOX_ISS_M15_CONTRACT if path.parent == research
                                                    else COMPLETE_M15_CONTRACT)
                return frame

            def predict(cfg, frame, ticker, *, fit_cache=None):
                contract = frame.attrs["source_contract"]
                if contract == SANDBOX_ISS_M15_CONTRACT:
                    self.assertEqual(fit_cache, output.with_suffix(".sandbox.fit") / "FRESH.bin")
                else:
                    self.assertIsNone(fit_cache)
                return {**prediction(at), "contract": contract}

            args = ["main.py", "--dir", str(legacy), "--sandbox-research-dir", str(research),
                    "--out", str(output), "--quick", "--follow-closed", "--sandbox-reuse-fit"]
            with (patch("sys.argv", args), patch("main.DataLoader.load_csv", side_effect=load),
                  patch("main.predict_ticker", side_effect=predict), self.assertLogs("ai2.main", "INFO")):
                self.assertEqual(main(), 0)

            legacy_records = json.loads(output.read_bytes())["tickers"]
            self.assertEqual(set(legacy_records), {"FRESH", "STALE", "BROKEN"})
            self.assertTrue(all(r["contract"] == COMPLETE_M15_CONTRACT for r in legacy_records.values()))
            chart_path = output.with_suffix(".sandbox.json")
            chart_records = json.loads(chart_path.read_bytes())["tickers"]
            self.assertEqual(set(chart_records), {"FRESH"})
            self.assertEqual(chart_records["FRESH"]["contract"], SANDBOX_ISS_M15_CONTRACT)
            issues = json.loads(chart_path.with_suffix(".inputs.json").read_bytes())["issues"]
            self.assertEqual(issues, {"STALE": "prediction_input_stale", "BROKEN": "prediction_calculation_failed"})

    def test_parallel_sources_publish_without_waiting_for_the_other_directory(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            complete, sandbox = root / "complete", root / "sandbox"
            output = root / "predictions.json"
            chart = output.with_suffix(".sandbox.json")
            for directory in (complete, sandbox):
                directory.mkdir()
                for ticker in ("A", "Z"):
                    (directory / (ticker + ".csv")).touch()
            at = pd.Timestamp.now(tz="UTC").floor("15min")
            bars = DataLoader.generate_synthetic_data(400)
            bars.index = pd.date_range(end=at - pd.Timedelta(minutes=15), periods=400, freq="15min")
            published = {output: Event(), chart: Event()}

            def load(path):
                path = Path(path)
                is_sandbox = path.parent == sandbox
                if path.stem == "Z":
                    other_output = output if is_sandbox else chart
                    if not published[other_output].wait(timeout=3):
                        raise TimeoutError("The other source could not publish while this source was running")
                    if not is_sandbox:
                        raise ValueError("invalid complete CSV")
                frame = bars.iloc[:-3].copy() if path.stem == "Z" else bars.copy()
                frame.attrs["source_contract"] = SANDBOX_ISS_M15_CONTRACT if is_sandbox else COMPLETE_M15_CONTRACT
                return frame

            def predict(cfg, frame, ticker, *, fit_cache=None):
                contract = frame.attrs["source_contract"]
                if contract == SANDBOX_ISS_M15_CONTRACT:
                    self.assertEqual(fit_cache, chart.with_suffix(".fit") / "A.bin")
                else:
                    self.assertIsNone(fit_cache)
                return {**prediction(at), "contract": contract}

            def publish(cfg, ticker, path, record, **options):
                result = write_prediction(cfg, ticker, path, record, **options)
                if result:
                    published[path].set()
                return result

            args = ["main.py", "--dir", str(complete), "--sandbox-research-dir", str(sandbox),
                    "--out", str(output), "--quick", "--follow-closed", "--sandbox-workers", "2", "--sandbox-reuse-fit"]
            with (patch("sys.argv", args), patch("main.DataLoader.load_csv", side_effect=load),
                  patch("main.predict_ticker", side_effect=predict), patch("main.write_prediction", side_effect=publish),
                  patch("main.ProcessPoolExecutor", side_effect=lambda n, **kwargs: ThreadPoolExecutor(n)) as pool,
                  self.assertLogs("ai2.main", "INFO") as logs):
                self.assertEqual(main(), 0)
            pool.assert_called_once()
            self.assertEqual(pool.call_args.args, (2,))
            self.assertNotIn("TimeoutError", "\n".join(logs.output))
            for path, contract, issue in ((output, COMPLETE_M15_CONTRACT, "prediction_calculation_failed"),
                                          (chart, SANDBOX_ISS_M15_CONTRACT, "prediction_input_stale")):
                records = json.loads(path.read_bytes())["tickers"]
                self.assertEqual(set(records), {"A"})
                self.assertEqual(records["A"]["contract"], contract)
                status = json.loads(path.with_suffix(".inputs.json").read_bytes())
                self.assertEqual(status["issues"], {"Z": issue})

    def test_other_tickers_keep_publication_time_and_stale_csv_cannot_rollback(self):
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp) / "predictions.json"
            at = pd.Timestamp.now(tz="UTC") - pd.Timedelta(minutes=5)
            self.assertTrue(publish_prediction(output, "15min", 10, "A", prediction(at), merge=True))
            first = json.loads(output.read_bytes())["tickers"]["A"]
            with ThreadPoolExecutor(max_workers=4) as pool:
                jobs = [pool.submit(publish_prediction, output, "15min", 10, ticker,
                                    prediction(at), merge=True) for ticker in ("B", "C", "D", "E")]
                self.assertTrue(all(job.result() for job in jobs))
            snapshot = output.read_bytes()
            result = json.loads(snapshot)
            self.assertEqual(set(result["tickers"]), {"A", "B", "C", "D", "E"})
            self.assertEqual(result["tickers"]["A"], first)
            self.assertFalse(publish_prediction(output, "15min", 10, "A",
                                                {**prediction(at), "expected_return": .1}, merge=True))
            self.assertFalse(publish_prediction(output, "15min", 10, "A",
                                                prediction(at - pd.Timedelta(minutes=15)), merge=True))
            self.assertEqual(output.read_bytes(), snapshot)


if __name__ == "__main__":
    unittest.main()
