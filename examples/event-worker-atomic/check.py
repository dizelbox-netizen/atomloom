"""Independent synthetic fixture reference only; durable native tests separate."""
import json
from pathlib import Path
p=Path(__file__).resolve().parent
envelope=json.loads((p/"event.json").read_text())
assert set(envelope)=={"specversion","id","source","type","time","data"}
rows=envelope["data"]["observations"]
assert all(type(r["value"]) is int and -(2**63)<=r["value"]<2**63 for r in rows)
result={k:[r for r in rows if r["label"]==k] for k in ("review","unknown")}
assert result==json.loads((p/"expected-worker-input.json").read_text())
assert {k+"_count":len(v) for k,v in result.items()}==json.loads((p/"expected-worker-output.json").read_text())
assert result["review"][0]["value"]==-(2**63) and result["unknown"][0]["value"]==2**63-1
print("PASS independent synthetic label routing and exact signed-int input/output fixture; no native execution")
