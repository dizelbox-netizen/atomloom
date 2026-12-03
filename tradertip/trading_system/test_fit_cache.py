import copy
import hashlib
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import numpy as np
import pandas as pd

from config import CONFIG
from fit_cache import DIGEST_SIZE, fit_models
import models
from path_fit_cache import fit_path_models


@unittest.skipUnless(models.TORCH_OK, "neural backend unavailable")
class FitCacheTests(unittest.TestCase):
    def test_reuses_identical_fit_and_recovers_from_different_inputs_and_bad_state(self):
        cfg = copy.deepcopy(CONFIG)
        cfg.LGBM_PARAMS["n_estimators"] = 2
        cfg.TCN_PARAMS.update(input_dim=2, num_channels=[4], seq_len=5, max_epochs=1)
        cfg.ATTENTION_PARAMS.update(input_dim=2, d_model=4, n_heads=2, num_layers=1, seq_len=5, max_epochs=1)
        rng = np.random.default_rng(42)
        fit = (rng.normal(size=(40, 3)), rng.normal(size=40),
               rng.normal(size=(20, 3)), rng.normal(size=20))
        names = ["a", "b", "c"]
        observation = rng.normal(size=(10, 3))

        def prediction(path=None, inputs=fit):
            ensemble = models.build_models(cfg)
            fit_models(ensemble, cfg, names, inputs, path)
            return [model.predict(observation) for model in ensemble]

        with tempfile.TemporaryDirectory() as tmp:
            cache = Path(tmp) / "fit" / "TEST.bin"
            baseline = prediction(cache)
            original = cache.read_bytes()
            with patch.object(models.TorchEnsembleModel, "fit", side_effect=AssertionError("unexpected training")):
                np.testing.assert_array_equal(prediction(cache), baseline)
                self.assertEqual(cache.read_bytes(), original)

            altered = tuple(values.copy() for values in fit)
            altered[-1][0] += .01  # even early stopping inputs invalidate weights
            np.testing.assert_array_equal(prediction(cache, altered), prediction(inputs=altered))
            self.assertNotEqual(cache.read_bytes()[:DIGEST_SIZE], original[:DIGEST_SIZE])

            cfg.SEED += 1
            old_key = cache.read_bytes()[:DIGEST_SIZE]
            seeded = prediction(cache, altered)
            self.assertNotEqual(cache.read_bytes()[:DIGEST_SIZE], old_key)
            np.testing.assert_array_equal(seeded, prediction(inputs=altered))

            valid = cache.read_bytes()
            # Simulate a structurally truncated state which passes the digest
            # check and fails only after restore has instantiated a network.
            body = valid[2 * DIGEST_SIZE:-8]
            cache.write_bytes(valid[:DIGEST_SIZE] + hashlib.sha256(body).digest() + body)
            np.testing.assert_array_equal(prediction(cache, altered), seeded)
            self.assertEqual(cache.read_bytes(), valid)

            cache.write_bytes(valid[:-1] + bytes([valid[-1] ^ 1]))
            np.testing.assert_array_equal(prediction(cache, altered), seeded)
            self.assertEqual(cache.read_bytes(), valid)


@unittest.skipUnless(models.LGBM_OK, "LightGBM backend unavailable")
class PathFitCacheTests(unittest.TestCase):
    def test_reuses_only_matching_horizon_fit_inputs(self):
        rng = np.random.default_rng(12)
        index = pd.date_range("2026-06-01 08:00", periods=180, freq="15min", tz="Europe/Moscow")
        features = rng.normal(size=(len(index), 2))
        closes = 100 * np.exp(rng.normal(scale=.002, size=len(index)).cumsum())

        def prediction(path=None, values=features, prices=closes, clock=index, cut=100, trees=5):
            estimator = models.PathQuantiles([2, 6], {"n_estimators": trees, "n_jobs": 1},
                                              clock, pd.Timedelta(minutes=15))
            fit_path_models(estimator, ["a", "b"], values, prices, cut, path)
            estimator.calibrate_bands(values, prices, cut, 140)
            return estimator.predict_median(values[-20:], 2), estimator.band, estimator.validate(values, prices, 140)

        def assert_same(a, b):
            np.testing.assert_array_equal(a[0], b[0])
            self.assertEqual(a[1:], b[1:])

        with tempfile.TemporaryDirectory() as tmp:
            cache = Path(tmp) / "TEST.quantiles"
            baseline = prediction(cache)
            original = cache.read_bytes()
            with patch.object(models.PathQuantiles, "fit", side_effect=AssertionError("unexpected training")):
                assert_same(prediction(cache), baseline)
            self.assertEqual(cache.read_bytes(), original)

            altered_features = features.copy()
            altered_features[2, 0] += .01
            altered_closes = closes.copy()
            altered_closes[4] *= 1.001
            for change in ({"values": altered_features}, {"prices": altered_closes},
                           {"clock": index + pd.Timedelta(minutes=15)}, {"cut": 90}, {"trees": 6}):
                with self.subTest(change=list(change)):
                    cache.write_bytes(original)
                    assert_same(prediction(cache, **change), prediction(**change))
                    self.assertNotEqual(cache.read_bytes()[:DIGEST_SIZE], original[:DIGEST_SIZE])

            damaged = b"{"
            cache.write_bytes(original[:DIGEST_SIZE] + hashlib.sha256(damaged).digest() + damaged)
            assert_same(prediction(cache), baseline)
            self.assertEqual(cache.read_bytes(), original)


if __name__ == "__main__":
    unittest.main()
