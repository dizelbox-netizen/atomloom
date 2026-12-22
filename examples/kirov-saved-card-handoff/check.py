"""Independent synthetic proof; native execution is explicitly separate."""
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
from tempfile import TemporaryDirectory

PREPARE = Path(__file__).resolve().with_name("prepare.py")
PLAN = "6cd8275790a80d7013ceda0c56d7e63a7fc2bbe3ea1c6d67171a5ae3fe67dbd6"
M2_ID = "m2bomber:990763001"
# Twenty zero digits exercise the upper grammar bound; never visit this URL.
MIR_FIXTURE_KEY = "0" * 20
MIR_ID = "mirkvartir:" + MIR_FIXTURE_KEY
M2_URL = "https://ru.m2bomber.com/obj/990763001/view/house-sell/synthetic/owner-test/"
MIR_URL = "https://dom.mirkvartir.ru/" + MIR_FIXTURE_KEY + "/"
NEVER = "synthetic-html-never-echo"


def m2():
    return f'''<!doctype html><meta property="og:url" content="{M2_URL}">
<meta property="og:title" content="Учебный дом">
<meta property="place:location:latitude" content="58.2">
<meta property="place:location:longitude" content="49.255555">
<address class="fullcard-address">Кировская область, Учебный адрес</address>
<p class="fullcard-desc">{NEVER}</p><span id="fullPriceValueHolder">9007199254740993 ₽</span>\r\n'''


def mir():
    product = {"@type":"Product","name":"Продажа дома, купить","description":"Учебная карточка",
               "offers":{"url":MIR_URL,"price":2750001,"priceCurrency":"RUB","availability":"https://schema.org/InStock",
                         "availableAtOrFrom":{"address":{"streetAddress":"Учебный пример","addressRegion":"Кировская область"},
                                              "geo":{"latitude":"58.3","longitude":"49.35"}}}}
    return '<!doctype html><script type="application/ld+json">'+json.dumps(product,ensure_ascii=False)+"</script>"


def main(tool, template):
    with TemporaryDirectory(prefix="atomloom-kirov-handoff-") as tmp:
        root=Path(tmp)
        output=root/"private"
        output.mkdir(mode=0o700)
        m=root/"private-m2-path.html"; m.write_bytes(m2().encode())
        n=root/"private-mir-path.html"; n.write_bytes(mir().encode())
        polygon=root/"polygon.json"
        polygon.write_text(json.dumps([{"lon_e6":x,"lat_e6":y} for x,y in
            ((49000000,58000000),(50000000,58000000),(50000000,59000000),(49000000,59000000))]))
        old_changed={"id":MIR_ID,"source":"mirkvartir","price_rub":2750000,"lat_e6":58300000,"lon_e6":49350000}
        unobserved={"id":"m2bomber:990763003","source":"m2bomber","price_rub":4000000,"lat_e6":58210000,"lon_e6":49260000}
        prior_outside={"id":"m2bomber:990763004","source":"m2bomber","price_rub":9223372036854775807,"lat_e6":57200000,"lon_e6":49300000}
        previous=root/"private-previous-path.json"
        previous.write_text(json.dumps([old_changed,unobserved,prior_outside]))
        pins_before={p:p.read_bytes() for p in (m,n,previous,polygon)}

        def raw_prepare(name, prior, changes=None):
            flags={"binary":tool,"template":template,"m2-html":m,"m2-id":M2_ID,"m2-url":M2_URL,
                   "mir-html":n,"mir-id":MIR_ID,"mir-url":MIR_URL,"polygon":polygon,"directory":output,"name":name}
            flags.update(changes or {})
            args=[sys.executable,"-I","-B",PREPARE]
            for k,v in flags.items():
                args.extend(("--"+k,v))
            args.extend(("--previous",prior) if prior else ("--initial",))
            return subprocess.run(args, cwd=root,capture_output=True,timeout=18)

        def assert_redacted(r):
            for secret in (NEVER, m.name, n.name, previous.name, M2_URL, MIR_URL, str(root)):
                assert secret.encode() not in r.stdout and secret.encode() not in r.stderr

        def stage(name, prior, changes=None):
            r=raw_prepare(name,prior,changes)
            assert_redacted(r)
            assert r.returncode==0 and not r.stderr,r
            state=json.loads(r.stdout)
            assert state["status"]=="prepared_not_run" and state["coverage"]=="partial_saved_cards"
            assert state["staging_cleanup"]=="complete",state
            assert set(state)=={"status","coverage","staging_cleanup","captures","plan_sha256","workspace_sha256"}
            assert state["plan_sha256"]==PLAN
            p=output/name
            raw=p.read_bytes()
            assert state["workspace_sha256"]==hashlib.sha256(raw).hexdigest()
            assert set(json.loads(raw)) == {"format","version","formula","inputs"}
            assert stat.S_IMODE(p.stat().st_mode)==0o600
            data=json.loads(json.loads(raw)["inputs"])
            assert [row["source"] for row in data["cards"]]==["m2bomber","mirkvartir"]
            for cap, row in zip(state["captures"],data["cards"],strict=True):
                raw_html=row["html"].encode()
                assert cap == dict(id=row["id"],source=row["source"],bytes=len(raw_html),sha256=hashlib.sha256(raw_html).hexdigest())
            return p,data,state["workspace_sha256"]

        def run(path, workspace_pin, fail=False):
            p = subprocess.run([tool,"run-workspace",path,"--expect-plan",PLAN,"--expect-workspace",workspace_pin],
                               cwd=root,capture_output=True,timeout=15)
            if fail:
                assert p.returncode!=0 and not p.stdout and b"synthetic-html-never-echo" not in p.stderr
            else:
                assert p.returncode==0 and not p.stderr,p.stderr
                return json.loads(p.stdout)

        initial, init_data, init_pin = stage("initial.json",None)
        assert init_data["previous"]==[]
        assert [r["html"].encode() for r in init_data["cards"]]==[m.read_bytes(),n.read_bytes()]
        first=run(initial,init_pin)
        assert [r["id"] for r in first["new"]]==[M2_ID,MIR_ID] and first["price_changes"]==first["unobserved"]==[]
        updated, prepared, pin = stage("review.json",previous)
        assert set(prepared)=={"cards","previous","polygon"}
        assert prepared["previous"]==[old_changed,unobserved,prior_outside]
        a=run(updated,pin)
        assert a["coverage"]=="partial_saved_cards"
        assert [r["id"] for r in a["new"]]==[M2_ID] and a["new"][0]["price_rub"]==9007199254740993
        assert a["price_changes"]==[dict(id=MIR_ID,source="mirkvartir",before_price_rub=2750000,after_price_rub=2750001)]
        assert a["unobserved"]==[unobserved] and a["next_snapshot"][:2]==[unobserved,prior_outside]
        assert [r["id"] for r in a["next_snapshot"]]==[unobserved["id"],prior_outside["id"],M2_ID,MIR_ID]
        reusable=root/"reusable.json"
        reusable.write_text(json.dumps(a["next_snapshot"],ensure_ascii=False))
        repeat, _, repeat_pin = stage("repeat.json", reusable)
        b=run(repeat,repeat_pin)
        assert b["price_changes"]==b["new"]==[] and b["unobserved"]==a["unobserved"] and b["next_snapshot"]==a["next_snapshot"]

        wrong=root/"wrong-canonical.html"; wrong.write_bytes(m.read_bytes().replace(b"990763001",b"990763099"))
        wrong_ws, _, wrong_pin = stage("wrong-canonical.json",previous,{"m2-html":wrong})
        run(wrong_ws,wrong_pin,True)  # Preparing a transport does not check HTML semantics.
        symlink=root/"not-regular.html"; symlink.symlink_to(m)
        pipe=root/"pipe"; os.mkfifo(pipe)
        bad_utf=root/"bad-utf.html";bad_utf.write_bytes(b"<html>\xff")
        oversized=root/"too-big.html"; oversized.write_bytes(b"A"*(32*1024+1))
        public = root / "public"
        public.mkdir()
        public.chmod(0o755)  # Set the refusal fixture independently of caller umask.
        folder_alias=root/"folder-alias";folder_alias.symlink_to(output)
        destination_alias=output/"alias.json";destination_alias.symlink_to(m)
        at_cap=root/"at-cap.html"
        at_cap.write_bytes(m.read_bytes()+b" "*(32*1024-len(m.read_bytes())))
        _, at_cap_data, _ = stage("exact-cap.json",previous,{"m2-html":at_cap})
        assert len(at_cap_data["cards"][0]["html"].encode())==32*1024
        stale=root/"template-copy.json";stale.write_bytes(template.read_bytes()+b" ")
        dup=root/"duplicate.json";dup.write_text('[{"id":"synthetic","id":"duplicate"}]')
        def refuse(name, changes=None, prior=previous):
            p=raw_prepare(name,prior,changes)
            assert_redacted(p)
            assert p.returncode==1 and not p.stdout and set(json.loads(p.stderr))=={"error"},p
            assert not any(x.name.startswith(".atomloom-stage-") for x in output.iterdir())
        for bad in (symlink, pipe, bad_utf, oversized):
            refuse("bad.json",{"m2-html":bad})
        for bad in (public,folder_alias):
            refuse("bad.json",{"directory":bad})
        refuse("bad.json",{"m2-id":MIR_ID})
        refuse("bad.json",{"mir-url":M2_URL})
        refuse("bad.json",{"template":stale})
        refuse("bad.json",prior=dup)
        refuse("../out.json")
        refuse("alias.json")
        original=updated.read_bytes()
        refuse("review.json")
        assert not (output/"bad.json").exists() and not (root/"out.json").exists()
        assert updated.read_bytes()==original and destination_alias.is_symlink()
        with ThreadPoolExecutor(max_workers=2) as pool:
            contenders = [pool.submit(raw_prepare,"race.json",prior) for prior in (None, previous)]
            replies = [f.result(timeout=20) for f in contenders]
        for reply in replies:
            assert_redacted(reply)
        assert sorted(r.returncode for r in replies)==[0,1]
        loser=next(r for r in replies if r.returncode)
        winner=next(r for r in replies if not r.returncode)
        committed=(output/"race.json").read_bytes()
        assert not loser.stdout and json.loads(loser.stderr)=={"error":"output_exists"}
        assert json.loads(winner.stdout)["workspace_sha256"]==hashlib.sha256(committed).hexdigest()
        assert not any(x.name.startswith(".atomloom-stage-") for x in output.iterdir())
        assert all(p.read_bytes()==raw for p,raw in pins_before.items())
    print("Local saved-card handoff: two exact inputs, private no-clobber workspace, separate native initial/change/repeat; no sold inference.")
    

if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: check.py BUILT_ATOMLOOM REVIEWED_TEMPLATE")
    main(*(Path(p).resolve(strict=True) for p in sys.argv[1:]))
