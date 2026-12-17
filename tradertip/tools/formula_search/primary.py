"""Versioned, network-free replay for discovery. Never relabel earlier receipts."""
import json

from search import PERIODS, STATE, file_digest, pack, replay, replay_engine, checked_receipt, sha


def versions(directory):
    names = ("replay", "replay-long", "replay-extra")
    if directory.is_symlink() or any((directory/name).is_symlink() for name in names):
        raise ValueError("unexpected replay binary")
    return {name: file_digest(directory/name) for name in names}


def bind(selection, engines):
    updated = dict(selection)
    for field, name in (("warmupEngine", "replay-long"), ("extraEngine", "replay-extra")):
        if field in updated:
            updated[field] = engines[name]
    return updated


def accelerated(scope, home=STATE):
    """Require a local matching benchmark before opting in to a new replay build."""
    cfg = home/"acceleration.json"
    if not cfg.exists():
        return scope
    if cfg.is_symlink():
        raise ValueError("unexpected acceleration configuration")
    proof = json.loads(cfg.read_bytes())
    old = sha(pack(scope))
    if (scope["schema"] != 2 or old != proof["legacyScope"]
            or scope["executionAuthorized"] is not False or scope["validatedOOS"] is not False
            or proof["legacyEngines"] != versions(home/"bin")
            or proof["engines"] != versions(home/"comparison/bin")
            or proof["executionAuthorized"] is not False or proof["validatedOOS"] is not False
            or not all(proof["matches"].get(n, 0) >= 2 for n in proof["engines"])
            or proof["mismatches"] != 0):
        raise ValueError("offline benchmark does not match the study or binaries")
    return dict(scope, schema=3, legacyScope=old, legacyEngines=proof["legacyEngines"], engines=proof["engines"])


class Study:
    def __init__(self, scope, home=STATE):
        self.scope = scope
        self.folder = home/sha(pack(scope))
        self.legacy = self.engines = None
        if scope["schema"] == 3:
            base = dict(scope, schema=2)
            for k in ("legacyScope", "legacyEngines", "engines"):
                del base[k]
            self.legacy = home/sha(pack(base))
            self.engines = home/"comparison/bin"
            if (self.legacy.name != scope["legacyScope"] or self.legacy.is_symlink()
                    or scope["executionAuthorized"] is not False or scope["validatedOOS"] is not False):
                raise ValueError("unexpected parent study")
            self.check_versions()
        elif scope["schema"] != 2:
            raise ValueError("unsupported primary study")
        if self.folder.is_symlink():
            raise ValueError("unexpected study directory")

    def check_versions(self):
        if self.engines and (versions(self.engines) != self.scope["engines"]
                             or versions(self.legacy.parent/"bin") != self.scope["legacyEngines"]):
            raise ValueError("offline replay build changed")

    def actual(self, original):
        if not self.engines:
            return original
        if any(original.get(k) != v for k, v in self.scope["account"].items()
               if k not in ("tickers", "strategies")):
            raise ValueError("selection account differs from primary study")
        # Validate the references in the original selection before rebinding.
        self.check_versions()
        if bind(original, self.scope["legacyEngines"]) != original:
            raise ValueError("unrecognized source simulator")
        replay_engine(original, None)
        return bind(original, self.scope["engines"])

    def read(self, original):
        # A pair is indivisible. Never combine periods from different engines.
        actual = self.actual(original)
        sources = [(self.folder, actual, self.engines)]
        if self.legacy:
            sources.append((self.legacy, original, None))
        for directory, sel, engines in sources:
            key = sha(pack(sel))
            paths = [directory/f"{key}.{period}.json" for period in PERIODS]
            if not all(path.is_file() for path in paths):
                continue
            _, digest = replay_engine(sel, engines)
            records = [checked_receipt(path, sel, p, digest if engines else None)
                       for path, p in zip(paths, PERIODS)]
            if all(records):
                return directory.name, [r["data"] for r in records]
        return None

    def execute(self, original):
        actual = self.actual(original)
        data = [replay(self.folder, actual, p, engines=self.engines) for p in PERIODS]
        self.check_versions()
        return self.folder.name, data

    def prioritize_retries(self, ordered):
        if not self.legacy or not (self.legacy/"retry.json").is_file():
            return ordered
        stalled = json.loads((self.legacy/"retry.json").read_bytes())
        return sorted(ordered, key=lambda k: k not in stalled)
