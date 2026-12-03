"""Exercise actual installed core models when optional libraries are unavailable."""
import json
import os
from pathlib import Path
import subprocess
import sys
import unittest

from models import LGBM_OK


class OptionalBackendTests(unittest.TestCase):
    def test_optional_dependencies_do_not_prevent_core_fit_and_reload(self):
        profiles = [(["torch", "matplotlib", "lightgbm"], "sklearn")]
        if LGBM_OK:
            profiles.insert(0, (["torch", "matplotlib"], "lightgbm"))
        for blocked, expected_backend in profiles:
            with self.subTest(blocked=blocked):
                script = r'''import builtins,json,sys,tempfile
from pathlib import Path
blocked=set(json.loads(sys.argv[1]))
original=builtins.__import__
def guarded(name,*args,**kwargs):
 if name.split('.')[0] in blocked:raise ImportError('optional dependency deliberately unavailable: '+name)
 return original(name,*args,**kwargs)
builtins.__import__=guarded
sys.path.insert(0,sys.argv[2])
import numpy as np
from config import Config
import models,metrics
from sklearn.ensemble import HistGradientBoostingRegressor
assert not models.TORCH_OK and not metrics.MPL_OK
assert models.LGBM_OK == ('lightgbm' not in blocked)
cfg=Config()
cfg.LGBM_PARAMS.update(n_estimators=5,n_jobs=1,verbosity=-1)
adapters=models.build_models(cfg)
assert [m.name for m in adapters]==['lgbm']
model=adapters[0]
rng=np.random.default_rng(42)
x=rng.normal(size=(120,4));y=.01*x[:,0]
model.fit(x[:90],y[:90],x[90:105],y[90:105])
prediction=model.predict(x[105:])
assert prediction.shape==(15,) and np.isfinite(prediction).all()
if 'lightgbm' in blocked:assert isinstance(model.model,HistGradientBoostingRegressor)
with tempfile.TemporaryDirectory() as directory:
 path=Path(directory)/'fixture.pkl'
 model.save(path);model.load(path)
 np.testing.assert_allclose(model.predict(x[105:]),prediction,rtol=0,atol=0)
assert metrics.MetricsCalculator().plot_equity_curve([]) is None
print(json.dumps(dict(adapters=[m.name for m in adapters],backend='sklearn' if 'lightgbm' in blocked else 'lightgbm',synthetic=True)))
'''
                command = [sys.executable, "-I", "-B", "-c", script,
                           json.dumps(blocked), str(Path(__file__).resolve().parent)]
                result = subprocess.run(command, env=dict(os.environ), text=True,
                                        capture_output=True, timeout=30)
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                receipt = json.loads(result.stdout.splitlines()[-1])
                self.assertEqual(receipt["adapters"], ["lgbm"])
                self.assertEqual(receipt["backend"], expected_backend)
                self.assertTrue(receipt["synthetic"])

    def test_missing_required_core_dependency_fails_explicitly(self):
        script = r'''import builtins,sys
original=builtins.__import__
def guarded(name,*args,**kwargs):
 if name.split('.')[0] in ('torch','lightgbm','sklearn'):raise ImportError('core dependency deliberately unavailable: '+name)
 return original(name,*args,**kwargs)
builtins.__import__=guarded
sys.path.insert(0,sys.argv[1])
try:import models
except ImportError as error:
 assert 'sklearn' in str(error)
 print('CORE_DEPENDENCY_UNAVAILABLE')
else:raise AssertionError('missing required dependency was silently accepted')
'''
        result = subprocess.run([sys.executable, "-I", "-B", "-c", script,
                                 str(Path(__file__).resolve().parent)],
                                env=dict(os.environ), text=True, capture_output=True, timeout=30)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("CORE_DEPENDENCY_UNAVAILABLE", result.stdout)


if __name__ == "__main__":
    unittest.main()
