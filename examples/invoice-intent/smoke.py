"""Independent receipt and rejection checks through an installed SDK wheel."""

from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli, formula = (Path(x).resolve(strict=True) for x in sys.argv[1:])
demo = Path(__file__).resolve().with_name("demo.py")
with tempfile.TemporaryDirectory(prefix="atomloom-invoice-intent-consumer-") as tmp:
    root = Path(tmp)
    def run(text, name, reject=None):
        dest = root / f"{name}.json"
        # Nonexistent executable on rejected text proves validation happens
        # before any dependency on the engine.
        executable = cli if reject is None else root / "must-not-execute"
        proc = subprocess.run([sys.executable, "-I", demo, "--binary", executable,
                               "--formula", formula, "--out", dest, text],
                              cwd=root, capture_output=True, timeout=18)
        assert not proc.stderr, proc.stderr
        receipt = json.loads(proc.stdout)
        if reject:
            assert proc.returncode == 1 and receipt == {"state":"rejected","code":reject}
            assert not dest.exists()
        else:
            assert proc.returncode == 0 and receipt["state"] == "local_preview"
            assert receipt["formula_id"] == "invoice-total"
            assert receipt["outputs"] == {"subtotal":{"currency":"RUB","minor":87850},
                                          "total":{"currency":"RUB","minor":112750}}, receipt
            assert receipt["workspace_sha256"] == sha256(dest.read_bytes()).hexdigest()
            saved = json.loads(dest.read_bytes())
            assert saved["formula"].startswith("loom 1;") and json.loads(saved["inputs"])["quantity"] == 7
            assert "money.multiply@1.0.0" in saved["formula"] and "money.add@1.0.0" in saved["formula"]
            return receipt["plan_hash"]

    a = run("Посчитай 7 × ₽125,50 + ₽249 за доставку", "a")
    b = run("Посчитай 7 товаров по 125,50 ₽ и доставку 249 ₽", "b")
    assert a == b
    run("Посчитай 7 × ₽125,50 + €249 за доставку", "mixed", "currency_mismatch")
    run("Посчитай как обычно, включи доставку", "ambiguous", "unsupported_request")
    assert set(p.name for p in root.iterdir()) == {"a.json","b.json"}

print("Invoice intent: 2 phrases select the same existing plan; exact 112750 RUB minor; mixed currencies and unknown phrases do not run.")
