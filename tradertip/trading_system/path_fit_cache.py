"""Reuse fitted price-horizon models for the same closed-session history."""

from contextlib import suppress
from functools import lru_cache, partial
import hashlib
import json
import logging
from pathlib import Path
import platform
import tempfile

import numpy as np
import pandas as pd

from fit_cache import DIGEST_SIZE, MAX_BYTES
import models
import validation

logger = logging.getLogger("ai2.path_fit_cache")


@lru_cache(maxsize=1)
def _code_id():
    code = hashlib.sha256()
    for name in (models.__file__, validation.__file__, __file__):
        code.update(Path(name).read_bytes())
    return code.hexdigest()


def _fit_key(path_model, names, features, closes, cut):
    options = (_code_id(), platform.machine(), models.lgb.__version__, np.__version__, pd.__version__,
               str(path_model.index.dtype), str(path_model.step), path_model.p, path_model.horizons,
               names, cut)
    digest = hashlib.sha256(json.dumps(options, sort_keys=True).encode())
    for values in (path_model.index.asi8, features, closes):
        array = np.ascontiguousarray(values)
        digest.update(repr((array.dtype.str, array.shape)).encode())
        digest.update(memoryview(array).cast("B"))
    return digest.digest()


class _PathPredictor:
    def __init__(self, booster, threads):
        self.predict = partial(booster.predict, num_threads=threads)


def _restore(path, key, path_model, width):
    try:
        if path.parent.is_symlink() or path.is_symlink() or not path.is_file():
            return False
        with path.open("rb") as source:
            raw = source.read(MAX_BYTES + 1)
    except OSError as error:
        logger.warning("%s: кэш обучения горизонтов недоступен: %s", path.stem, error)
        return False
    if len(raw) > MAX_BYTES or raw[:DIGEST_SIZE] != key:
        return False
    checksum, body = raw[DIGEST_SIZE:2 * DIGEST_SIZE], raw[2 * DIGEST_SIZE:]
    if checksum != hashlib.sha256(body).digest():
        return False
    try:
        saved = json.loads(body)
        horizons = {str(h): h for h in path_model.horizons}
        if not isinstance(saved, dict) or not saved.keys() <= horizons.keys():
            return False
        restored = {}
        for name, model_text in saved.items():
            if not isinstance(model_text, str) or not model_text.startswith("tree\n"):
                return False
            booster = models.lgb.Booster(model_str=model_text)
            if booster.num_feature() != width:
                return False
            restored[horizons[name]] = _PathPredictor(booster, path_model.p.get("n_jobs"))
    except (ValueError, models.lgb.basic.LightGBMError):
        return False
    path_model.models = restored
    return True


def _save(path, key, path_model):
    saved = {h: model.booster_.model_to_string() for h, model in path_model.models.items()}
    body = json.dumps(saved, sort_keys=True).encode()
    if len(body) + 2 * DIGEST_SIZE > MAX_BYTES:
        return
    temporary = None
    try:
        if path.parent.is_symlink() or path.is_symlink():
            return
        path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as target:
            temporary = Path(target.name)
            target.write(key + hashlib.sha256(body).digest() + body)
        temporary.replace(path)
    except OSError as error:
        logger.warning("%s: не удалось сохранить кэш обучения горизонтов: %s", path.stem, error)
    finally:
        if temporary is not None:
            with suppress(OSError):
                temporary.unlink(missing_ok=True)


def fit_path_models(path_model, names, features, closes, cut, path=None):
    key = None
    if path is not None and models.LGBM_OK and path_model.index is not None:
        try:
            key = _fit_key(path_model, names, features, closes, cut)
        except OSError as error:
            logger.warning("%s: версия обучения горизонтов недоступна: %s", path.stem, error)
    if key is not None and _restore(path, key, path_model, features.shape[1]):
        logger.info("%s: повторно использованы модели горизонтов", path.stem)
        return
    path_model.fit(features, closes, cut)
    if key is not None:
        _save(path, key, path_model)
