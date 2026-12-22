"""Check one repaired draft, fresh failure, determinism and no overwrites."""
import json
from pathlib import Path
from runpy import run_path
import sys
from tempfile import TemporaryDirectory

fixture = run_path(str(Path(__file__).resolve().with_name("repair.py")))
ROOT, repair = fixture["ROOT"], fixture["repair"]

binary = Path(sys.argv[1]).resolve(strict=True)
with TemporaryDirectory(prefix="atomloom-repair-check-") as tmp:
    d = Path(tmp)
    good = d / "receipt.json"
    result = repair(binary, 27, ROOT / "fresh.json", good)
    assert result == repair(binary, 27, ROOT / "fresh.json")
    assert json.loads(good.read_bytes()) == result
    assert result["split"]["regression"]["improvements"] == 1
    assert result["split"]["fresh"]["candidate"]["correct"] == 2
    assert result["document"]["steps"][0]["use"] == "integer.multiply@1.0.0"
    before = good.read_bytes()
    try:
        repair(binary, 27, ROOT / "fresh.json", good)
    except FileExistsError:
        assert good.read_bytes() == before
    else:
        raise AssertionError("overwrote review artifact")
    held = json.loads((ROOT / "fresh.json").read_bytes())
    for i, (key, val, want) in enumerate((("expected", {"total":31}, "review_not_ready"),
                                         ("input", {"a":3, "b":4}, "suite_overlap"))):
        fresh, absent = d / f"fresh{i}.json", d / f"rejected{i}.json"
        fresh.write_text(json.dumps([{**held[0], key:val}, held[1]]))
        try:
            repair(binary, 27, fresh, absent)
        except ValueError as error:
            assert str(error) == want and not absent.exists()
        else:
            raise AssertionError("published a failed fresh check")
print("Seeded repair: one known case fixed, two fresh cases passed, blocked contaminated or failing holdout.")
