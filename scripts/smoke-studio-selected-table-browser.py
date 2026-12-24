"""Optional actual browser QA against an owned disposable local Studio only."""
import argparse,json
from urllib.parse import urlsplit
from playwright.sync_api import sync_playwright,expect

p=argparse.ArgumentParser()
p.add_argument("--url",required=True)
p.add_argument("--chrome",required=True)
a=p.parse_args();u=urlsplit(a.url)
assert u.scheme=="http" and u.hostname=="127.0.0.1" and u.port and u.port!=7071
assert not u.path.strip("/") and not u.query and not u.fragment
origin=f"http://127.0.0.1:{u.port}"
source="loom 1;\nformula paged_output;\ninput observations: records;\noutput table = $inputs.observations;\n"
rows=[{"n":i} for i in range(41)]
rows[0]={"a":None,"n":-2**63}
rows[-1]={"n":2**63-1,"z":"null"}
sample=json.dumps({"observations":rows},ensure_ascii=False)
with sync_playwright() as pw:
    browser=pw.chromium.launch(executable_path=a.chrome,headless=True)
    try:
        ctx=browser.new_context(accept_downloads=False,service_workers="block")
        ctx.route("**/*",lambda route:route.continue_() if route.request.url.startswith(origin+"/") or route.request.url.startswith("blob:") else route.abort())
        page=ctx.new_page();errors=[];posts=[]
        page.on("pageerror",lambda e:errors.append(str(e)))
        page.on("request",lambda q:posts.append(q.post_data_json) if q.method=="POST" and q.url==origin+"/api/preview" else None)
        page.goto(origin+"/#editor")
        page.locator("#formula").fill(source);page.locator("#inputs").fill(sample)
        with page.expect_response(lambda r:r.url==origin+"/api/preview") as run:
            page.locator('button[value="preview"]').click()
        assert run.value.ok and json.loads(run.value.json()["outputs"])=={"table":rows}
        panel=page.locator("#studio-selected-table");panel.wait_for(state="visible")
        raw=page.locator("#result").text_content()
        assert len(posts)==1 and posts[0]["execute"] is True
        panel.locator("summary").click()
        page.locator("#studio-selected-table-output").select_option("table")
        region=page.locator("#studio-selected-table-region")
        expect(region).to_be_hidden()
        page.locator("#studio-selected-table-show").click()
        expect(region.locator("tbody tr")).to_have_count(20)
        expect(region.locator("thead th")).to_have_text(["a","n","z"])
        expect(region.locator("tbody tr").first.locator("td")).to_have_text(["null",str(-2**63),"Нет поля"])
        expect(page.locator("#studio-selected-table-status")).to_have_text("Строки 1–20 из 41.")
        expect(page.locator("#studio-selected-table-prev")).to_be_disabled()
        page.locator("#studio-selected-table-next").click()
        expect(region.locator("tbody tr")).to_have_count(20)
        expect(page.locator("#studio-selected-table-status")).to_have_text("Строки 21–40 из 41.")
        page.locator("#studio-selected-table-next").click()
        expect(region.locator("tbody tr")).to_have_count(1)
        expect(region.locator("tbody tr").first.locator("td")).to_have_text(["Нет поля",str(2**63-1),'"null"'])
        expect(page.locator("#studio-selected-table-next")).to_be_disabled()
        page.locator("#studio-selected-table-prev").click()
        expect(region.locator("tbody tr")).to_have_count(20)
        assert len(posts)==1 and page.locator("#result").text_content()==raw
        assert page.locator("#formula").input_value()==source and page.locator("#inputs").input_value()==sample
        page.locator("#inputs").fill('{"observations":[]}')
        expect(panel).to_be_hidden()
        expect(region).to_be_hidden()
        expect(page.locator("#studio-selected-table-next")).to_be_disabled()
        assert len(posts)==1 and errors==[]
        ctx.close()
    finally:browser.close()
print("Actual isolated Studio Chrome: typed 41 records, global headers, exact int64/null/missing across pages; only one Preview, stale page discarded.")
