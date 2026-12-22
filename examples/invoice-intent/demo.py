"""Bounded Russian invoice-intent adapter. No LLM, payment or network."""

from __future__ import annotations

import argparse
import asyncio
from hashlib import sha256
import json
from pathlib import Path
import re
import tempfile

from atomloom import AsyncEngine, EngineError
from atomloom.reviewed_catalog import ReviewedFormula, TypedGoal, select_reviewed

SOURCE_PIN = "b4ec9be5b8d0f31bd288605f6f1b9f62af6c81aa63495df0b1cdeeb2e81029b1"
PLAN_PIN = "0ce73754ed6a22b108ae1f33b996951457da79379a1d4c2cca465af8dca8255b"
GOAL = TypedGoal("invoice-with-shipping", {"unit_price":"money", "quantity":"int64", "shipping":"money"},
                 {"subtotal":"money", "total":"money"})
CURRENCY = {"₽": "RUB", "€":"EUR", "$":"USD"}
QUANTITY = r"(?P<quantity>[1-9][0-9]{0,8})"
UNIT = r"(?P<unit>[0-9]{1,16}(?:[,.][0-9]{1,2})?)"
SHIPPING = r"(?P<shipping>[0-9]{1,16}(?:[,.][0-9]{1,2})?)"
PATTERNS = [
    re.compile(rf"посчитай {QUANTITY} *[×хx*] *(?P<uc>[₽€$]) *{UNIT} *\+ *(?P<sc>[₽€$]) *{SHIPPING} за доставку[.?]?"),
    re.compile(rf"посчитай {QUANTITY} (?:товаров|товара|товар) по {UNIT} *(?P<uc>[₽€$]) и доставку {SHIPPING} *(?P<sc>[₽€$])[.?]?"),
]


def parse_request(text: str) -> dict:
    if len(text) > 256 or len(text.encode("utf-8")) > 512 or any(c in text for c in "\r\n\0"):
        raise EngineError("unsupported_request")
    normalized = re.sub(r"[ \t\u00a0\u202f]+", " ", text.strip()).casefold()
    match = next((x for pattern in PATTERNS if (x := pattern.fullmatch(normalized))), None)
    if match is None:
        raise EngineError("unsupported_request")

    def money(number: str, symbol: str):
        whole, _, fraction = number.replace(",", ".").partition(".")
        return {"currency": CURRENCY[symbol], "minor": int(whole) * 100 + int(fraction.ljust(2, "0"))}

    unit = money(match["unit"], match["uc"])
    shipping = money(match["shipping"], match["sc"])
    if unit["currency"] != shipping["currency"]:
        raise EngineError("currency_mismatch")
    return {"unit_price": unit, "quantity": int(match["quantity"]), "shipping": shipping}


async def run(binary: Path, formula_path: Path, text: str, destination: Path) -> dict:
    inputs = parse_request(text)
    if destination.exists() or destination.is_symlink():
        raise EngineError("conflict")
    source = formula_path.read_bytes()
    if sha256(source).hexdigest() != SOURCE_PIN:
        raise EngineError("conflict")
    entry = ReviewedFormula("invoice-total", GOAL.intent, GOAL.inputs, GOAL.outputs, source, SOURCE_PIN, PLAN_PIN)
    engine = AsyncEngine(binary)
    match = await select_reviewed(engine, [entry], GOAL, inputs)
    if (match.status, match.formula_id, match.plan_sha256) != ("review_candidate", entry.id, PLAN_PIN):
        raise EngineError("invalid_version")
    formula = json.loads(source)
    editable = await engine.render_text(formula)
    if editable["plan_hash"] != PLAN_PIN:
        raise EngineError("invalid_version")
    workspace = (json.dumps({"format": "atomloom.studio.workspace", "version": 1, "formula": editable["source"],
                            "inputs": json.dumps(inputs, separators=(",", ":"))},
                            ensure_ascii=False, indent=2) + "\n").encode("utf-8")
    artifact = sha256(workspace).hexdigest()
    with tempfile.TemporaryDirectory(prefix="atomloom-invoice-intent-") as tmp:
        staged = Path(tmp) / "workspace.json"
        staged.write_bytes(workspace)
        contract = await engine.check_workspace(staged, expect_workspace=artifact)
        if contract["plan_hash"] != PLAN_PIN:
            raise EngineError("invalid_version")
        produced = await engine.run_pinned(formula, inputs, expect_plan=PLAN_PIN)
        if await engine.run_workspace(staged, expect_plan=PLAN_PIN, expect_workspace=artifact) != produced:
            raise EngineError("conflict")
    with destination.open("xb") as output:
        output.write(workspace)
    return {"state": "local_preview", "formula_id": entry.id, "plan_hash": PLAN_PIN,
            "workspace_sha256": artifact, "outputs": produced}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--formula", type=Path, default=Path(__file__).resolve().parents[1] / "invoice-total" / "flow.loom.json")
    parser.add_argument("request")
    args = parser.parse_args()
    try:
        receipt = asyncio.run(run(args.binary.resolve(), args.formula, args.request, args.out))
    except (EngineError, FileExistsError) as exc:
        print(json.dumps({"state":"rejected","code":exc.code if isinstance(exc,EngineError) else "conflict"}))
        return 1
    print(json.dumps(receipt, ensure_ascii=False, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
