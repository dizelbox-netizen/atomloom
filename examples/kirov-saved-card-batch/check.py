"""Stock CLI batch acceptance with four independently constructed local cards."""
import argparse
import copy
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def fixture_id(n):
    return str(n).zfill(20)


def m2(identifier, lat, lon, price):
    url = ("https://ru.m2bomber.com/obj/" + identifier
           + "/view/house-sell/synthetic-batch/example-house/")
    html = f"""<!doctype html><meta property="og:url" content="{url}">
<meta property="og:title" content="Учебный дом">
<meta property="place:location:latitude" content="{lat}">
<meta property="place:location:longitude" content="{lon}">
<address class="fullcard-address">Кировская область, Синтетический учебный адрес</address>
<p class="fullcard-desc">Учебный объект; нет реального объявления.</p><span id="fullPriceValueHolder">{price} ₽</span>"""
    return {"id":"m2bomber:"+identifier,"source":"m2bomber","url":url,"html":html}


def mir(identifier, lat, lon, price, active):
    url = "https://dom.mirkvartir.ru/" + identifier + "/"
    product = {"@type":"Product","name":"Продажа дома, купить",
               "description":"Учебный объект; нет реального объявления.",
               "offers":{"url":url,"price":price,"priceCurrency":"RUB",
                         "availability":"https://schema.org/"+("InStock" if active else "OutOfStock"),
                         "availableAtOrFrom":{"address":{"streetAddress":"Синтетический учебный адрес",
                                                          "addressRegion":"Кировская область"},
                                              "geo":{"latitude":lat,"longitude":lon}}}}
    payload = json.dumps(product, ensure_ascii=False, separators=(",", ":")).replace('"price":', '"price": ', 1)
    return {"id":"mirkvartir:"+identifier,"source":"mirkvartir","url":url,
            "html":'<!doctype html><script type="application/ld+json">'+payload+"</script>"}


def synthetic_inputs():
    first = m2(fixture_id(101), "0.2", "0.2", 3_000_001)
    skipped = mir(fixture_id(102), "0.2", "0.2", 2_100_009, False)
    outside = m2(fixture_id(103), "0.5", "0.5", 3_000_003)
    changed = mir(fixture_id(104), "0.2", "0.2", 2_100_004, True)
    previous = [
        {"id":changed["id"], "source":"mirkvartir", "price_rub":2_000_004,
         "lat_e6":200_000, "lon_e6":200_000},
        {"id":skipped["id"], "source":"mirkvartir", "price_rub":2_000_002,
         "lat_e6":200_000, "lon_e6":200_000},
        {"id":"m2bomber:"+fixture_id(105), "source":"m2bomber", "price_rub":9223372036854775807,
         "lat_e6":500_000, "lon_e6":500_000},
    ]
    return {"cards":[first, skipped, outside, changed], "previous":previous,
            "polygon":[{"lon_e6":x, "lat_e6":y} for x,y in
                       ((100_000,100_000),(300_000,100_000),(300_000,300_000),(100_000,300_000))]}


WORKSPACE_NAME = "kirov-saved-card-batch.workspace.json"
WORKSPACE_SHA256 = "5ceb9431293adc97747f3c2bf7520ba4b611f10dc2c09e7513416b4144b42f26"
WORKSPACE_PLAN = "6cd8275790a80d7013ceda0c56d7e63a7fc2bbe3ea1c6d67171a5ae3fe67dbd6"


def workspace_bytes(formula, inputs):
    document = {"format":"atomloom.studio.workspace", "version":1,
                "formula":formula, "inputs":json.dumps(inputs,ensure_ascii=False,indent=2)}
    return (json.dumps(document,ensure_ascii=False,indent=2)+"\n").encode("utf-8")


def main():
    parser=argparse.ArgumentParser()
    parser.add_argument("binary",type=Path)
    parser.add_argument("formula",type=Path)
    parser.add_argument("--workspace-out",type=Path,help="write a verified workspace to a new file")
    args=parser.parse_args()
    binary=args.binary.resolve(strict=True)
    formula=args.formula.resolve(strict=True)
    inputs=synthetic_inputs()
    first, skipped, _, changed=inputs["cards"]
    old_changed, old_skipped, prior_outside=inputs["previous"]
    ids=lambda rows:[row["id"] for row in rows]
    with tempfile.TemporaryDirectory(prefix="atomloom-saved-card-batch-") as scratch:
        path=Path(scratch,"input.json")
        def run(v, succeeds=True):
            path.write_text(json.dumps(v,ensure_ascii=False),encoding="utf-8")
            r=subprocess.run([binary,"run-text",formula,"--input",path],cwd=scratch,
                             stdin=subprocess.DEVNULL,capture_output=True,timeout=20,check=False)
            if succeeds:
                if r.returncode or r.stderr:
                    raise SystemExit("Native pure batch failed: "+r.stderr.decode("utf-8")[:180])
                return json.loads(r.stdout)
            require(r.returncode!=0 and not r.stdout and b"never-echo" not in r.stderr,
                    "Batch returned partial data or echoed rejected HTML")

        a=run(inputs)
        formula_raw=formula.read_bytes()
    require(hashlib.sha256(formula_raw).hexdigest()=="7e5af554b9b322d9ce8474036f53d3ae3fc63a2150c8154fb48f0b684d52914f",
            "Authored batch source component mismatched")
    workspace=workspace_bytes(formula_raw.decode("utf-8"),inputs)
        require(hashlib.sha256(workspace).hexdigest()==WORKSPACE_SHA256,
                "Deterministic Studio workspace digest mismatched")
        require(Path(__file__).with_name(WORKSPACE_NAME).read_bytes()==workspace,
                "Checked-in Studio workspace differs from the emitted source and synthetic inputs")
        transport=Path(scratch,"workspace.json")
        transport.write_bytes(workspace)
        def native_workspace(*options):
            r=subprocess.run([binary,*options,"--expect-workspace",WORKSPACE_SHA256],
                             cwd=scratch,stdin=subprocess.DEVNULL,capture_output=True,timeout=20,check=False)
            require(r.returncode==0 and not r.stderr,"Pinned stock workspace check failed")
            return json.loads(r.stdout)
        contract=native_workspace("check-workspace",transport)
        require(contract["plan_hash"]==WORKSPACE_PLAN,"Reviewed workspace plan mismatched")
        require(native_workspace("run-workspace",transport,"--expect-plan",WORKSPACE_PLAN)==a,
                "Workspace execution differed from ordinary native run-text")
        require(a["coverage"]=="partial_saved_cards" and
                a["card_outcomes"]==[{"id":i["id"],"source":i["source"],"state":state} for i,state in
                    zip(inputs["cards"],("observed","no_positive_observation","observed","observed"),strict=True)],
                "Wrong ordered per-card statuses")
        require(ids(a["new"])==[first["id"]] and a["new"][0]["price_rub"]==3_000_001
                and a["price_changes"]==[{"id":changed["id"],"source":"mirkvartir",
                    "before_price_rub":2_000_004,"after_price_rub":2_100_004}]
                and a["unobserved"]==[old_skipped]
                and ids(a["next_snapshot"])==[skipped["id"],prior_outside["id"],first["id"],changed["id"]]
                and a["next_snapshot"][:2]==[old_skipped,prior_outside], "Initial exact reconciliation mismatch")
        repeat=copy.deepcopy(inputs)
        repeat["previous"]=a["next_snapshot"]
        repeat["cards"][3]=mir(changed["id"].split(":",1)[1],"0.2","0.2",2_100_004,False)
        b=run(repeat)
        require(b["new"]==[] and b["price_changes"]==[] and ids(b["unobserved"])==[skipped["id"],changed["id"]]
                and b["next_snapshot"]==[old_skipped,prior_outside,a["next_snapshot"][3],a["next_snapshot"][2]],
                "Repeat falsely removed or changed a prior observation")
        for cards in ([{**first,"source":"mirkvartir"}],[{**first,"id":"m2bomber:"+fixture_id(999)}],
                      [first,{**first,"url":first["url"].rstrip("/")}],
                      [first,{**skipped,"html":"never-echo invalid card"}],
                      [{**first,"html":"never-echo"+"X"*32768}],
                      [m2(fixture_id(910+i),"0.2","0.2",1) for i in range(9)],[]):
            run({**inputs,"cards":cards},False)
    if args.workspace_out is not None:
        try:
            with args.workspace_out.open("xb") as target:
                target.write(workspace)
        except FileExistsError:
            raise SystemExit("Workspace destination already exists; not overwritten.")
    print("Local batch: four selected cards, partial coverage, exact two-run carry, closed refusal and pinned Studio workspace verified.")


if __name__=="__main__":
    main()
