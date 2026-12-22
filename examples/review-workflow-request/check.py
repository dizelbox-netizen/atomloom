"""Synthetic native acceptance; run this separately from the review command."""
from importlib.util import module_from_spec, spec_from_file_location
import json
from pathlib import Path
import sys
from tempfile import TemporaryDirectory

# Load only the checked-in example, including under Python isolated mode.
source = Path(__file__).resolve().with_name("review.py")
spec = spec_from_file_location("atomloom_workflow_review_fixture", source)
if spec is None or spec.loader is None:
    raise RuntimeError("review example module is unavailable")
router = module_from_spec(spec)
spec.loader.exec_module(router)
AMBIGUOUS, FAMILIES, ROOT = router.AMBIGUOUS, router.FAMILIES, router.ROOT
native, review = router.native, router.review

binary = Path(sys.argv[1]).resolve()
with TemporaryDirectory(prefix="atomloom-workflow-check-") as tmp:
    folder = Path(tmp)
    no_output = folder / "nothing.json"
    for request in (AMBIGUOUS, "неизвестный запрос", "сверь два снимка записей и отправь результат"):
        assert review(Path("/nonexistent"), request, destination=no_output)["status"] == "clarify"
        assert not no_output.exists()
    for family, (phrase, _, _, pin) in FAMILIES.items():
        out = folder / (family + ".json")
        base = ROOT / family
        assert review(binary, phrase)["plan_hash"] == pin
        chosen = review(binary, AMBIGUOUS, family, base / "input.json", out)
        assert chosen["status"] == "review_candidate"
        result = json.loads(native(binary, "run-workspace", out, "--expect-plan", pin,
                                   "--expect-workspace", chosen["workspace_sha256"]))
        assert result == json.loads((base / "expected.json").read_text())
        try:
            review(binary, phrase, samples=base / "input.json", destination=out)
        except FileExistsError:
            pass
        else:
            raise AssertionError("review replaced existing artifact")
        print(f"{family}: reviewed, editable and separately executed against its exact native golden")
