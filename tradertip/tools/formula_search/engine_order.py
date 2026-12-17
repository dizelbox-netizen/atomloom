"""Resolve tied scores in the same order as the captured Laboratory roster."""
import re
import json


def calibration_for(root, release):
    """Preserve the reference proof. Other releases need their own decision replay."""
    from search import pack, sha
    ref = root / "calibration.json"
    if root.is_symlink() or ref.is_symlink():
        raise ValueError("unexpected calibration path")
    reference = json.loads(ref.read_bytes())
    if reference["release"] == release:
        return reference
    if not isinstance(release, str) or not re.fullmatch("[a-f0-9]{64}", release):
        raise ValueError("invalid release")
    path = root / "confirmations" / (release + ".json")
    if path.parent.is_symlink() or path.is_symlink() or not path.is_file():
        raise ValueError("release requires decision replay")
    evidence = json.loads(path.read_bytes())
    if (evidence["reference"] != sha(pack(reference)) or evidence["release"] != release
            or evidence["decision"] != reference["receipt"] or evidence["controls"] != reference["experiment"]
            or evidence["executionAuthorized"] is not False or evidence["validatedOOS"] is not False
            or not re.fullmatch("[a-f0-9]{64}", evidence["orderSource"])
            or evidence["exactControls"] != 20 or evidence["matchedDecision"] is not True):
        raise ValueError("inconsistent decision confirmation")
    return dict(reference, release=release, confirmation=sha(pack(evidence)))

def bind_order(selection):
    seen, numbers, rows = set(), set(), []
    for rule in selection["strategies"]:
        idea=rule.get("idea","")
        number=rule.get("number")
        if (not isinstance(idea,str) or not re.fullmatch(r"IDEA-[0-9a-f]{64}",idea) or idea in seen
                or "replayRevision" in rule or "parent" in rule or type(number) is not int
                or number <= 0 or number in numbers):
            raise ValueError("expected distinct, unmodified Laboratory revisions")
        seen.add(idea)
        numbers.add(number)
        rows.append(dict(rule,replayRevision=idea))
    if not rows:
        raise ValueError("empty roster")
    return dict(selection,strategies=rows)


def compare_assignments(home, report, *, progress=None):
    """Replay only real Laboratory revisions. Experimental IDs have no engine order."""
    import json
    from primary import versions, bind
    from search import PERIODS, pack, sha, replay, save, pins
    from ranking import summarize
    from stability import ledger, pairs
    from session import replay_scope

    root=home/"engine-order"
    proof=root/"calibration.json"
    if not proof.exists():
        return None
    if root.is_symlink() or proof.is_symlink():
        raise ValueError("unexpected order study path")
    binaries=root/"bin"
    scope=report["scope"]
    calibration=calibration_for(root,scope["release"])
    identity=versions(binaries)
    if (calibration["engines"]!=identity or calibration["release"]!=scope["release"]
            or calibration["inputs"]!=scope["inputs"] or scope["inputs"]!=pins()
            or calibration["exactControls"]!=20 or calibration["matchedDecision"] is not True
            or calibration["executionAuthorized"] is not False or calibration["validatedOOS"] is not False
            or report["executionAuthorized"] is not False or report["validatedOOS"] is not False
            or report["dataKind"]!="PREVIOUSLY_VIEWED_HISTORY"):
        raise ValueError("unverified engine ranking or simulation inputs")
    assignments=report["portfolios"]
    if sha(pack(assignments["active"]["selection"]))!=scope["roster"]:
        raise ValueError("active roster changed")
    configs={}
    for name in ("active","lab","strict"):
        if name not in assignments:
            continue
        s=assignments[name]["selection"]
        if name=="strict" and any(not r.get("idea") for r in s["strategies"]):
            continue
        active=assignments["active"]["selection"]
        if (s["environment"]!="SANDBOX" or any(s[k]!=active[k] for k in
                ("trading","longCapacity","maxOrderShare","uncappedEntries"))
                or bind(s,scope["engines"])!=s):
            raise ValueError("portfolio settings changed")
        configs[name]=bind_order(bind(s,identity))

    base=dict(release=scope["release"],roster=scope["roster"],inputs=scope["inputs"],engines=identity,
              tieBreak="revision",executionAuthorized=False,validatedOOS=False)
    if "confirmation" in calibration:
        base["confirmation"]=calibration["confirmation"]
    folder=root/sha(pack(base))
    if folder.is_symlink():
        raise ValueError("unexpected receipt path")
    results={}
    with replay_scope():
        for name,sel in configs.items():
            data=[]
            for period in PERIODS:
                if progress is not None:progress(name,period,len(pairs(sel)))
                data.append(replay(folder,sel,period,engines=binaries))
            closed=[]
            for record in data:
                for run in record["Runs"]:
                    book=ledger(run,set(pairs(sel)))
                    closed.append(book["closedRub"])
            results[name]=dict(selection=sha(pack(sel)),pairs=len(pairs(sel)),ledgerClosedRub=closed,
                               receipts=[sha(pack(d)) for d in data],**summarize(data,joint=True))
    if versions(binaries)!=identity or pins()!=scope["inputs"] or calibration_for(root,scope["release"])!=calibration:
        raise ValueError("engine order study changed")
    result=dict(scope=base,portfolios=results,source=sha(pack(report)),
                sourcePlan=report["sourcePlan"],sourceVerified=report["review"]["done"],
                dataKind=report["dataKind"],executionAuthorized=False,validatedOOS=False)
    save(folder/(sha(pack(result))+".json"),result)
    return result


def publish(home, report, *, progress=None):
    """Keep historical numeric-control reports immutable, including their original hash."""
    from search import pack,sha,save
    result=compare_assignments(home,report,progress=progress)
    if result is None:
        return
    import json
    if json.loads((home/"latest.json").read_bytes())["sha256"]!=result["source"]:
        raise ValueError("comparison changed during engine replay")
    pointer=dict(source=result["source"],scope=sha(pack(result["scope"])),result=sha(pack(result)))
    save(home/"engine-order/latest.json",pointer)
    if (home/"engine-order-failure.json").is_file():
        save(home/"engine-order-failure.json",dict(source=None))


def publish_optional(home, report, *, progress=None):
    """A failed additional validation cannot cancel an independent numeric study."""
    from search import pack,sha,save
    try:
        publish(home,report,progress=progress)
    except Exception as exc:
        # Do not copy potentially sensitive arguments or paths into status data.
        save(home/"engine-order-failure.json",dict(source=sha(pack(report)),cause=type(exc).__name__))


def summary(home, source_digest, snapshot_matches):
    import json
    from search import pack,sha
    root=home/"engine-order"
    if not (root/"calibration.json").is_file():
        return {"state":"not_configured"}
    if not snapshot_matches:
        return {"state":"snapshot_changed"}
    try:
        failure=home/"engine-order-failure.json"
        if failure.is_file() and json.loads(failure.read_bytes())["source"]==source_digest:
            return {"state":"unverified"}
        pointer=json.loads((root/"latest.json").read_bytes())
        if pointer["source"]!=source_digest:
            return {"state":"outdated"}
        if not all(re.fullmatch(r"[a-f0-9]{64}",pointer[k]) for k in ("scope","result")):
            raise ValueError("invalid digest")
        result=json.loads((root/pointer["scope"]/(pointer["result"]+".json")).read_bytes())
        proof=calibration_for(root,result["scope"]["release"])
        if (sha(pack(result))!=pointer["result"] or sha(pack(result["scope"]))!=pointer["scope"]
                or result["source"]!=source_digest or result["dataKind"]!="PREVIOUSLY_VIEWED_HISTORY"
                or proof["exactControls"]!=20 or proof["matchedDecision"] is not True
                or proof["executionAuthorized"] is not False or proof["validatedOOS"] is not False
                or result["scope"]["executionAuthorized"] is not False or result["scope"]["validatedOOS"] is not False
                or result["executionAuthorized"] is not False or result["validatedOOS"] is not False
                or result["scope"]["engines"]!=proof["engines"] or result["scope"]["release"]!=proof["release"]
                or result["scope"].get("confirmation")!=proof.get("confirmation")
                or result["scope"]["inputs"]!=proof["inputs"] or result["scope"]["tieBreak"]!="revision"):
            raise ValueError("unconfirmed engine order report")
        return dict(state="verified",verifiedPairs=result["sourceVerified"],sha256=pointer["result"],
                    dataKind=result["dataKind"],portfolios={k:dict(pairs=r["pairs"],flags=r["flags"],
                            netRub={code:m["NetRub"]for code,m in r["metrics"].items()})
                            for k,r in result["portfolios"].items()})
    except (KeyError,TypeError,ValueError,OSError,AttributeError):
        return {"state":"unverified"}
