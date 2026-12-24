"""Owned-loopback actual Chrome acceptance. Requires separately built pinned candidate."""
import argparse, hashlib, json, pathlib, re, subprocess
from playwright.sync_api import sync_playwright, expect
ap=argparse.ArgumentParser()
ap.add_argument("--binary",required=True)
ap.add_argument("--binary-sha256",required=True)
ap.add_argument("--tree",required=True)
ap.add_argument("--chrome",required=True)
a=ap.parse_args()
B=pathlib.Path(a.binary).resolve(strict=True);tree=pathlib.Path(a.tree).resolve(strict=True)
R=tree/"examples/market-history-experiment"
sha=lambda b:hashlib.sha256(b).hexdigest()
assert sha(B.read_bytes())==a.binary_sha256
cases=json.loads((R/"candidates.json").read_text())
assert len(cases)==20
sample=(R/"input.json").read_text();expected=json.loads((R/"expected.json").read_text())
def exact(x,y):
    assert type(x) is type(y)
    if isinstance(x,dict):
        assert x.keys()==y.keys()
        for k in x:exact(x[k],y[k])
    elif isinstance(x,list):
        assert len(x)==len(y)
        for v,w in zip(x,y):exact(v,w)
    else:assert x==y
with subprocess.Popen([str(B),"studio","--addr","127.0.0.1:0"],cwd=tree,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True) as server:
    try:
        line=server.stdout.readline().strip();assert re.fullmatch(r"AtomLoom Studio: http://127\.0\.0\.1:\d+/",line)
        origin=line.split()[-1].rstrip("/");assert not origin.endswith(":7071")
        with sync_playwright() as pw:
            browser=pw.chromium.launch(executable_path=a.chrome,headless=True,chromium_sandbox=True,args=["--disable-background-networking","--disable-extensions","--disable-sync","--no-first-run","--no-default-browser-check","--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1"])
            ctx=browser.new_context(service_workers="block");posts=[];errors=[];blocked=[]
            def guard(route):
                req=route.request
                if not (req.url.startswith(origin+"/") or req.url.startswith("blob:")):blocked.append("external");route.abort();return
                if req.method=="GET":route.continue_();return
                if req.method=="POST":
                    b=req.post_data_json
                    if req.url==origin+"/api/authoring" and b.get("action") in ("gallery_list_v1","gallery_item_v1","visual_describe"):
                        posts.append(b);route.continue_();return
                    if req.url==origin+"/api/preview" and type(b.get("execute")) is bool:
                        posts.append(b);route.continue_();return
                blocked.append("unexpected local");route.abort()
            ctx.route("**/*",guard);page=ctx.new_page();page.on("pageerror",lambda e:errors.append(str(e)));page.set_default_timeout(20000)
            def response(action,q=None,section=None):
                def matches(r):
                    if r.url!=origin+"/api/authoring" or r.request.method!="POST":return False
                    b=r.request.post_data_json
                    return b.get("action")==action and (q is None or b.get("q")==q) and (section is None or b.get("section","")==section)
                return matches
            page.goto(origin+"/#catalog")
            expect(page.locator("#market-history-title, #market-history-show")).to_have_count(0)
            expect(page.get_by_role("link",name="Создать исследовательский проект в Лаборатории")).to_be_visible()
            with page.expect_response(response("gallery_list_v1","market-history-")) as res:
                page.locator("#studio-library-search").fill("market-history-")
            meta=res.value.json();assert len(meta["items"])==16 and meta["next_cursor"] is not None
            with page.expect_response(response("gallery_list_v1","market-history-")) as res:
                page.locator("#studio-managed-gallery-next").click()
            nextmeta=res.value.json();assert len(nextmeta["items"])==4 and nextmeta["next_cursor"] is None
            assert {x["id"] for x in meta["items"]+nextmeta["items"]}=={c["id"] for c in cases}
            assert not any(b.get("action")=="gallery_item_v1" or b.get("execute") is True for b in posts)
            for i,c in enumerate(cases):
                id=c["id"];source=(R/c["file"]).read_text();assert sha(source.encode())==c["sha256"]
                dirty=f"loom 1; formula dirty_{i}; output n=9223372036854775807;";dirtyinputs='{"unchanged":-9223372036854775808}'
                page.goto(origin+"/#editor");formula=page.locator("#formula");inputs=page.locator("#inputs");formula.fill(dirty);inputs.fill(dirtyinputs)
                page.goto(origin+"/#catalog")
                before_items=sum(b.get("action")=="gallery_item_v1" for b in posts);before_runs=sum(b.get("execute") is True for b in posts)
                with page.expect_response(response("gallery_list_v1",id)) as res:page.locator("#studio-library-search").fill(id)
                listing=res.value.json();assert len(listing["items"])==1 and listing["items"][0]["id"]==id
                meta=listing["items"][0];assert meta["format"]=="loom_bundle"
                card=page.locator("#studio-formula-cards article").filter(has=page.get_by_role("heading",name=meta["label"],exact=True))
                button=card.get_by_role("button",name="Открыть в редакторе: "+meta["label"],exact=True)
                page.once("dialog",lambda d:d.dismiss());button.click()
                expect(formula).to_have_value(dirty);expect(inputs).to_have_value(dirtyinputs)
                assert sum(b.get("action")=="gallery_item_v1" for b in posts)==before_items
                page.once("dialog",lambda d:d.accept())
                with page.expect_response(response("gallery_item_v1")) as res:button.click()
                item=res.value.json();assert item["id"]==id and item["formula"]==source and item["inputs"]==sample
                expect(formula).to_have_value(source);expect(inputs).to_have_value(sample)
                assert sum(b.get("execute") is True for b in posts)==before_runs
                with page.expect_response(lambda r:r.url==origin+"/api/preview" and r.request.method=="POST" and r.request.post_data_json.get("execute") is False) as res:
                    page.locator('button[value="inspect"]').click()
                ins=res.value.json();assert ins["bundle"] is True and not ins.get("outputs")
                page.locator("#visual-loom-from-editor").click()
                selector=page.locator("#visual-loom-section");expect(selector).to_be_visible()
                for section in ("local.paper_bar@1.0.0","local.market_signal@1.0.0"):
                    with page.expect_response(response("visual_describe",section=section)) as res:selector.select_option(section)
                    v=res.value.json();graph=v["graph"]
                    raw=source.split("def "+section+" {",1)[1].split("\n}\n",1)[0]
                    authored=set(re.findall(r"(?m)^  (?:let|assert|scan) ([A-Za-z0-9_]+) ",raw))
                    assert authored=={s["id"] for s in graph["steps"]}
                    assert graph["inputs"] and graph["outputs"] and all(s["effect"]=="pure" and s["output"] for s in graph["steps"])
                page.locator("a[data-studio-nav=editor]").click()
                expect(page.locator(".studio-shell")).to_have_attribute("data-view","editor")
                assert sum(b.get("execute") is True for b in posts)==before_runs
                with page.expect_response(lambda r:r.url==origin+"/api/preview" and r.request.method=="POST" and r.request.post_data_json.get("execute") is True) as res:
                    page.locator('button[value="preview"]').click()
                p=res.value.json();assert p["hash"]==ins["hash"];exact(json.loads(p["outputs"]),expected[id])
                assert sum(b.get("execute") is True for b in posts)==before_runs+1
                print(id,"exact open/Inspect/typed nested sections/explicit synthetic Preview",flush=True)
            assert not blocked and not errors,(blocked,errors)
            ctx.close();browser.close()
    finally:
        if server.poll() is None:server.terminate()
        server.wait(timeout=5)
