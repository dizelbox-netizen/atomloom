"""Owned native test server only. Explicit URL from a disposable loopback Studio.
Requires Playwright and an explicitly configured Chrome/Chromium executable.
Do not point at a user's running Studio or browser profile.
"""
import argparse
import hashlib
import json
from urllib.parse import urlsplit

from playwright.sync_api import sync_playwright

p = argparse.ArgumentParser()
p.add_argument("--url", required=True)
p.add_argument("--chrome", required=True)
a = p.parse_args()
u = urlsplit(a.url)
assert u.scheme == "http" and u.hostname == "127.0.0.1" and u.port and u.port != 7071 and not u.path.strip("/") and not u.query and not u.fragment
origin = f"http://127.0.0.1:{u.port}"
source = """loom 1;
formula run_evidence;
# Проверка UTF-8 🧪
input low: int64;
input high: int64;
let first = integer.add@1.0.0(left=$inputs.low,right=0);
let second = integer.add@1.0.0(left=$inputs.high,right=0);
output minimum=$steps.first;
output maximum=$steps.second;
"""
sample = '{"low":-9223372036854775808,"high":9223372036854775807}'
digest = lambda s: hashlib.sha256(s.encode("utf-8")).hexdigest()
with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=a.chrome, headless=True)
    context = browser.new_context(accept_downloads=True)
    context.route("**/*", lambda route: route.continue_() if route.request.url.startswith(origin+"/") or route.request.url.startswith("blob:") else route.abort())
    page = context.new_page()
    errors, posts = [], []
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.on("request", lambda request: posts.append(request.post_data) if request.method == "POST" and request.url == origin+"/api/preview" else None)
    page.goto(origin+"/#editor")
    page.locator("#formula").fill(source)
    page.locator("#inputs").fill(sample)
    button = page.locator("#download-run-evidence")
    assert not button.is_visible()
    with page.expect_response(lambda response: response.url == origin+"/api/preview" and response.request.method == "POST") as observed:
        page.locator('button[value="inspect"]').click()
    static = observed.value.json()
    assert static.get("trace_pure") is None and static.get("outputs") is None
    assert not button.is_visible()
    page.locator("#preview-trace").check()
    with page.expect_response(lambda response: response.url == origin+"/api/preview" and response.request.method == "POST") as observed:
        page.locator('button[value="preview"]').click()
    answer = observed.value.json()
    assert answer["trace_pure"] is True and len(answer["trace"]["steps"]) == 2
    button.wait_for(state="visible")
    old_count = len(posts)
    with page.expect_download() as download:
        button.click()
    archive = json.loads(download.value.path().read_bytes())
    assert len(posts) == old_count
    assert archive["source"] == source and archive["inputs_json"] == sample
    assert archive["outputs_json"] == answer["outputs"]
    assert json.loads(archive["outputs_json"]) == {"minimum": -(2**63), "maximum": 2**63-1}
    assert archive["source_sha256"] == digest(source)
    assert archive["inputs_sha256"] == digest(sample)
    assert archive["outputs_sha256"] == digest(answer["outputs"])
    assert archive["plan_sha256"] == answer["hash"] and archive["trace"] == answer["trace"]
    page.locator("#inputs").fill(sample+" ")
    button.wait_for(state="hidden")
    page.locator("#inputs").fill(sample)
    page.locator("#preview-trace").uncheck()
    with page.expect_response(lambda response: response.url == origin+"/api/preview" and response.request.method == "POST") as observed:
        page.locator('button[value="preview"]').click()
    assert observed.value.json().get("trace_pure") is None
    assert not button.is_visible()
    assert errors == [], errors
    context.close()
    browser.close()
print("Actual isolated Studio Chrome: exact evidence bytes (Min/Max), same-response plan/trace, no download execution, stale and untraced refusal.")
