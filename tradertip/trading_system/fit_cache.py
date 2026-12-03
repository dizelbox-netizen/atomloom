"""Reuse neural weights only for identical fit and early-stopping inputs."""
from contextlib import suppress
from functools import lru_cache
import hashlib
import json
import logging
from pathlib import Path
import platform
import tempfile

import numpy as np

import models

logger = logging.getLogger("ai2.fit_cache")
MAX_BYTES = 8 << 20
DIGEST_SIZE = hashlib.sha256().digest_size


@lru_cache(maxsize=1)
def _code_id():
    code = hashlib.sha256()
    for path in (Path(models.__file__), Path(__file__)):
        code.update(path.read_bytes())
    return code.hexdigest()


def _fit_key(cfg, names, inputs):
    torch = models.torch
    runtime = (_code_id(), platform.machine(), torch.__version__, np.__version__,
               torch.get_num_threads(), torch.get_num_interop_threads(),
               str(torch.get_default_dtype()), torch.backends.mkldnn.enabled)
    options = (runtime, cfg.SEED, cfg.TCN_PARAMS, cfg.ATTENTION_PARAMS,
               cfg.LGBM_PARAMS, names)
    key = hashlib.sha256(json.dumps(options, sort_keys=True).encode())
    for values in inputs:
        array = np.ascontiguousarray(values)
        key.update(repr((array.dtype.str, array.shape)).encode())
        key.update(memoryview(array).cast("B"))
    return key.digest()


def fit_models(ensemble, cfg, names, inputs, path=None):
    neural = ([model for model in ensemble if isinstance(model, models.TorchEnsembleModel)]
              if path is not None and models.TORCH_OK else [])
    if not neural:
        for model in ensemble:
            model.fit(*inputs)
        return
    try:
        key = _fit_key(cfg, names, inputs)
    except OSError as error:
        logger.warning("%s: версия обучения недоступна: %s", path.stem, error)
        key = None
    reused = key is not None and _restore(path, key, neural, inputs[0].shape[1])
    # The cheap tabular model also runs on a hit. Fit the full ensemble in the
    # original order on a miss to preserve the seeded neural training.
    for model in ensemble:
        if not reused or model not in neural:
            model.fit(*inputs)
    if reused:
        logger.info("%s: повторно использованы нейросети", path.stem)
    elif key is not None:
        _save(path, key, neural)


def _restore(path, key, neural, width):
    try:
        if path.parent.is_symlink() or path.is_symlink() or not path.is_file():
            return False
        with path.open("rb") as source:
            raw = source.read(MAX_BYTES + 1)
    except FileNotFoundError:
        return False
    except OSError as error:
        logger.warning("%s: кэш обучения недоступен: %s", path.stem, error)
        return False
    if len(raw) > MAX_BYTES or raw[:DIGEST_SIZE] != key:
        return False
    checksum, body = raw[DIGEST_SIZE:2 * DIGEST_SIZE], raw[2 * DIGEST_SIZE:]
    if checksum != hashlib.sha256(body).digest():
        return False

    offset = 0

    def take(dtype, shape):
        nonlocal offset
        count = int(np.prod(shape, dtype=np.int64))
        result = np.frombuffer(body, dtype, count, offset).reshape(shape).copy()
        offset += result.nbytes
        if not np.isfinite(result).all():
            raise ValueError("non-finite fitted weights or scaler")
        return result

    restored = []
    try:
        # Construct both models independently. A failed restore must leave
        # the cold run's model state and random number stream untouched.
        with models.torch.random.fork_rng(devices=[]):
            for model in neural:
                params = {**model.p, "input_dim": width}
                net = model.rebuild(params)
                state = {name: models.torch.from_numpy(take(tensor.numpy().dtype, tensor.shape))
                         for name, tensor in net.state_dict().items()}
                net.load_state_dict(state)
                center = take(np.float64, (width,))
                scale = take(np.float64, (width,))
                returns = take(np.float64, ()).item()
                if np.any(scale <= 0) or returns <= 0:
                    raise ValueError("invalid fitted scaler")
                restored.append((net, params, center, scale, returns))
        if offset != len(body):
            return False
    except (ValueError, RuntimeError):
        return False
    for model, values in zip(neural, restored, strict=True):
        model.net, model.p, model.input_center, model.input_scale, model.return_scale = values
    return True


def _save(path, key, neural):
    chunks = []
    for model in neural:
        chunks.extend(tensor.detach().numpy().tobytes() for tensor in model.net.state_dict().values())
        chunks.extend(np.asarray(values, dtype=np.float64).tobytes()
                      for values in (model.input_center, model.input_scale, model.return_scale))
    body = b"".join(chunks)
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
        logger.warning("%s: не удалось сохранить кэш обучения: %s", path.stem, error)
    finally:
        if temporary is not None:
            with suppress(OSError):
                temporary.unlink(missing_ok=True)
