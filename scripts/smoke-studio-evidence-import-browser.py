"""Optional real Chrome test against an owned disposable native Studio only."""
import argparse, hashlib, json
from urllib.parse import urlsplit
from playwright.sync_api import sync_playwright

p=argparse.ArgumentParser();p.add_argument("--url",required=True);p.add_argument("--chrome",required=True);args=p.parse_args()
u=urlsplit(args.url)
assert u.scheme=="http" and u.hostname=="127.0.0.1" and u.port and u.port!=7071 and not u.path.strip("/") and not u.query and not u.fragment
origin=f"http://127.0.0.1:{u.port}"
source="""loom 1;
formula restore_evidence;
# Проверка UTF-8
input min: int64;
input max: int64;
let a = integer.add@1.0.0(left=$inputs.min,right=0);
let b = integer.add@1.0.0(left=$inputs.max,right=0);
output below=$steps.a;
output above=$steps.b;
"""
sample='{"min":-9223372036854775808,"max":9223372036854775807}'
with sync_playwright() as pw:
    browser=pw.chromium.launch(executable_path=args.chrome,headless=True)
    ctx=browser.new_context(accept_downloads=True)
    ctx.route("**/*",lambda route:route.continue_() if route.request.url.startswith(origin+"/") or route.request.url.startswith("blob:") else route.abort())
    page=ctx.new_page();errors=[];posts=[]
    page.on("pageerror",lambda e:errors.append(str(e)))
    page.on("request",lambda q:posts.append(q.post_data_json) if q.method=="POST" and q.url==origin+"/api/preview" else None)
    page.goto(origin+"/#editor")
    page.locator("#formula").fill(source);page.locator("#inputs").fill(sample)
    page.locator("#preview-trace").check()
    page.locator('button[value="preview"]').click()
    page.locator("#download-run-evidence").wait_for(state="visible")
    with page.expect_download() as download:page.locator("#download-run-evidence").click()
    raw=download.value.path().read_bytes();archive=json.loads(raw)
    assert archive["source"]==source and archive["inputs_json"]==sample
    assert json.loads(archive["outputs_json"])=={"below":-2**63,"above":2**63-1}
    # Change the editor first. Choosing the archive must not change it or send a request.
    page.locator("#formula").fill("loom 1; formula changed; output n=1;")
    page.locator("#inputs").fill("{}")
    page.locator("#studio-evidence-import").evaluate("(x)=>x.parentElement.open=true")
    n=len(posts)
    page.locator("#studio-evidence-file").set_input_files({"name":"archive.json","mimeType":"application/json","buffer":raw})
    assert len(posts)==n
    assert page.locator("#studio-evidence-open").is_disabled()
    page.locator("#studio-evidence-verify").click()
    page.locator("#studio-evidence-historical").wait_for(state="visible")
    assert posts[-1]=={"formula":source,"inputs":"","execute":False,"contract":True}
    assert len(posts)==n+1
    assert page.locator("#studio-evidence-historical-text").text_content()==archive["outputs_json"]
    assert page.locator("#formula").input_value()!=source and page.locator("#inputs").input_value()=="{}"
    page.once("dialog",lambda dialog:dialog.dismiss())
    page.locator("#studio-evidence-open").click()
    assert page.locator("#formula").input_value()!=source
    page.once("dialog",lambda dialog:dialog.accept())
    page.locator("#studio-evidence-open").click()
    assert page.locator("#formula").input_value()==source and page.locator("#inputs").input_value()==sample
    assert len(posts)==n+1,posts
    assert not page.locator("#studio-evidence-historical").is_visible()
    assert errors==[],errors
    ctx.close();browser.close()
print("Actual isolated Studio Chrome: downloaded evidence reopened with raw Min/Max, source-only compile, historical output separate, declined/accepted explicit replacement, no new execution.")
