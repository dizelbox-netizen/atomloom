"""Independent finite closed-scalar response replay oracle; no remote APIs."""
import argparse
from collections import Counter
from copy import deepcopy
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def pin(raw):
    return sha256(raw).hexdigest()


def kind(v):
    return {str: "string", int: "int64", bool: "bool", type(None): "null",
            dict: "object", list: "array"}[type(v)]


def oracle(data):
    def response(doc, status):
        return json.loads(doc)["paths"][data["path"]]["get"]["responses"].get(str(status))

    def rule(doc):
        schema = response(doc, 200)["content"]["application/json"]["schema"]
        names = {k: {"type": {"integer": "int64", "boolean": "bool"}.get(v["type"], v["type"])}
                 for k, v in schema["properties"].items()}
        return dict(type="object", fields=names, required=schema["required"], allow_extra=False)

    def includes(a, b):
        return set(b["required"]) <= set(a["required"]) and all(
            k in b["fields"] and b["fields"][k] == v for k, v in a["fields"].items())

    def diagnostics(r, obj):
        if type(obj) is not dict:
            return [dict(path=[], code="type_mismatch", expected="object", actual=kind(obj))]
        out = []
        for k in sorted(set(obj) | set(r["fields"])):
            if k not in r["fields"]:
                out.append(dict(path=[k], code="unexpected_field", expected="absent", actual=kind(obj[k])))
            elif k not in obj and k in r["required"]:
                out.append(dict(path=[k], code="missing_field", expected=r["fields"][k]["type"], actual="missing"))
            elif k in obj and kind(obj[k]) != r["fields"][k]["type"]:
                out.append(dict(path=[k], code="type_mismatch", expected=r["fields"][k]["type"], actual=kind(obj[k])))
        return out

    before, after = rule(data["before_doc"]), rule(data["after_doc"])
    inclusion = dict(before_in_after=includes(before, after), after_in_before=includes(after, before))
    evidence = []
    for row in data["observations"]:
        body = json.loads(row["body"])
        x, y = diagnostics(before, body), diagnostics(after, body)
        ok_status = row["status"] == 200
        ok_length = int(row["content_length"][0]) == len(row["body"].encode())
        media = row["content_type"][0].split(";")[0].lower()
        def media_matches(doc):
            r = response(doc, row["status"])
            return r is not None and media in r.get("content", {})
        mb, ma = media_matches(data["before_doc"]), media_matches(data["after_doc"])
        a = ok_status and ok_length and mb and not x
        b = ok_status and ok_length and ma and not y
        classification = {(True, True): "both", (True, False): "before_only",
                          (False, True): "after_only", (False, False): "neither"}[a,b]
        evidence.append(dict(case=row["case"], observed_revision=row["observed_revision"],
            classification=classification, own_revision_pass=a if row["observed_revision"] == "before" else b,
            status_200=ok_status, length_matches=ok_length, before_media_matches=mb, after_media_matches=ma,
            before_diagnostics=x, after_diagnostics=y))
    rejected = sum(not row["own_revision_pass"] for row in evidence)
    phases = Counter(row["observed_revision"] for row in evidence)
    decision = ("manual_review" if rejected or not all(inclusion.values()) else
                "no_conflict_in_supplied_evidence" if phases["before"] and phases["after"] else
                "insufficient_revision_evidence")
    return dict(before_rule=before, after_rule=after, inclusion=inclusion, evidence=evidence,
                class_counts=dict(Counter(row["classification"] for row in evidence)),
                rejected_own_count=rejected, before_observed_count=phases["before"],
                after_observed_count=phases["after"], decision=decision)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli", type=Path)
    p.add_argument("--expected-cli-sha256", required=True)
    opts = p.parse_args()
    cli = opts.cli.resolve(strict=True)
    require(pin(cli.read_bytes()) == opts.expected_cli_sha256, "CLI pin mismatch")
    source, portable, inp, ws = [HERE / n for n in ("flow.loom", "flow.loom.json", "input.json", "workspace.json")]
    ws_raw = ws.read_bytes()
    w = json.loads(ws_raw)
    require(w["formula"].encode() == source.read_bytes() and w["inputs"].encode() == inp.read_bytes(), "Workspace bytes mismatch")
    sample = json.loads(inp.read_bytes())
    expected = oracle(sample)
    require(expected == json.loads((HERE/"expected.json").read_bytes()), "oracle/golden drift")
    require(expected["class_counts"] == {"before_only":1, "after_only":1, "both":1, "neither":5}, "fixture class drift")
    with tempfile.TemporaryDirectory(prefix="saved-api-contract-replay-") as td:
        work = Path(td)
        def call(*args, refuse=False):
            r = subprocess.run([str(cli),*(str(x) for x in args)],cwd=work,capture_output=True,timeout=20)
            if refuse:
                require(r.returncode==1 and not r.stdout and b"local-canary" not in r.stderr, f"{args[0]} refusal")
                return json.loads(r.stderr)["code"]
            require(not r.returncode and not r.stderr, f"{args[0]} failure")
            return r.stdout
        def replay(path, data):
            a=call("run-text",source,"--input",path)
            b=call("run",portable,"--input",path)
            require(a==b and json.loads(a)==oracle(data),"native/oracle mismatch")
            return a
        require(call("compile-text",source)==portable.read_bytes(),"portable bytes drift")
        contract=call("contract-text",source)
        require(contract==call("contract",portable)==call("check-workspace",ws,"--expect-workspace",pin(ws_raw)),"contract parity")
        plan=json.loads(contract)["plan_hash"]
        actual=replay(inp,sample)
        require(actual==call("run-workspace",ws,"--expect-plan",plan,"--expect-workspace",pin(ws_raw)),"workspace replay mismatch")
        call("check-workspace",ws,"--expect-workspace","0"*64,refuse=True)
        call("run-workspace",ws,"--expect-plan","0"*64,"--expect-workspace",pin(ws_raw),refuse=True)
        swapped=deepcopy(sample)
        swapped["before_doc"],swapped["after_doc"]=swapped["after_doc"],swapped["before_doc"]
        for row in swapped["observations"]:
            row["observed_revision"]="after" if row["observed_revision"]=="before" else "before"
        equivalent=deepcopy(sample);equivalent["after_doc"]=equivalent["before_doc"]
        equivalent["observations"]=[deepcopy(sample["observations"][2]) for _ in range(2)]
        equivalent["observations"][1]["case"]="shared-after";equivalent["observations"][1]["observed_revision"]="after"
        insufficient=deepcopy(equivalent);insufficient["observations"]=insufficient["observations"][:1]
        permuted=deepcopy(sample);permuted["observations"].reverse()
        utf8=deepcopy(sample);row=utf8["observations"][2];row["body"]=row["body"].replace('"c"','"é"');row["content_length"]=[str(len(row["body"].encode()))]
        for label,d,decision in [("swapped",swapped,"manual_review"),("equivalent",equivalent,"no_conflict_in_supplied_evidence"),("missing_phase",insufficient,"insufficient_revision_evidence"),("permuted",permuted,"manual_review"),("utf8",utf8,"manual_review")]:
            file=work/"case.json";file.write_text(json.dumps(d,ensure_ascii=False))
            require(json.loads(replay(file,d))["decision"]==decision,label)
        for label in ("duplicate","phase","bad_body","unsupported_schema"):
            d=deepcopy(sample)
            if label=="duplicate":d["observations"].append(deepcopy(d["observations"][0]))
            elif label=="phase":d["observations"][0]["observed_revision"]="local-canary"
            elif label=="bad_body":d["observations"][0]["body"]="[local-canary"
            else:
                m=json.loads(d["after_doc"]);m["paths"]["/readings"]["get"]["responses"]["200"]["content"]["application/json"]["schema"]["additionalProperties"]=True;d["after_doc"]=json.dumps(m)
            f=work/"bad.json";f.write_text(json.dumps(d))
            require(call("run-text",source,"--input",f,refuse=True)==call("run",portable,"--input",f,refuse=True),label)
    print(f"PASS {plan}: six exact independent positive cases both DSL, Workspace parity; four whole refusals both DSL and two stale pin refusals.")


if __name__ == "__main__":
    main()
