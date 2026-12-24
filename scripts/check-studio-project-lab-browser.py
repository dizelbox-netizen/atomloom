"""Explicit synthetic native Studio Lab browser smoke; no user workspace.
Run with Playwright on the owned test host: python check-studio-project-lab-browser.py --binary ... --native-sha256 ... --chrome ..."""
import argparse,base64,hashlib,json,os,pathlib,re,select,subprocess,tempfile
from playwright.sync_api import sync_playwright,expect
a=argparse.ArgumentParser()
for name in ("binary","native-sha256","chrome"):a.add_argument("--"+name,required=True)
args=a.parse_args();binary=pathlib.Path(args.binary).resolve(strict=True)
sha=lambda b:hashlib.sha256(b).hexdigest()
assert sha(binary.read_bytes())==args.native_sha256
assets=json.loads(subprocess.check_output([str(binary),"studio-assets"],timeout=15))
with tempfile.TemporaryDirectory(prefix="atomloom-project-lab-owned-") as temp:
    root=pathlib.Path(temp);home=root/"home";home.mkdir();owned=root/"server";owned.mkdir()
    env=dict(os.environ,HOME=str(home),TMPDIR=str(root),PYTHONDONTWRITEBYTECODE="1")
    for k in ("PYTHONPATH","PYTHONHOME"):env.pop(k,None)
    with subprocess.Popen([str(binary),"studio","--addr","127.0.0.1:0"],cwd=owned,env=env,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True) as server:
        try:
            assert select.select([server.stdout],[],[],20)[0]
            line=server.stdout.readline().strip();assert re.fullmatch(r"AtomLoom Studio: http://127\.0\.0\.1:\d+/",line),line
            origin=line.split()[-1].rstrip("/");assert not origin.endswith(":7071")
            with sync_playwright() as pw:
                browser=pw.chromium.launch(executable_path=args.chrome,headless=True,chromium_sandbox=True,args=["--disable-background-networking","--disable-extensions","--disable-sync","--no-first-run","--no-default-browser-check","--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1"])
                ctx=browser.new_context(service_workers="block",accept_downloads=True);page=ctx.new_page();page.set_default_timeout(15000)
                requests=[];blocked=[];errors=[];posts=[];downloads=[];replies=[]
                page.on("pageerror",lambda e:errors.append(str(e)))
                page.on("download",lambda item:downloads.append(item))
                permitted={"lab_project_list","lab_project_open","lab_project_inspect","lab_project_select","lab_project_status","lab_project_cancel","lab_project_download","lab_project_verify","lab_project_register","lab_project_register_dataset"}
                def guard(route):
                    r=route.request
                    if r.method=="GET" and (r.url in {origin+"/",origin+"/studio.js",origin+"/studio.css",origin+"/api/studio-build"} or r.url.startswith("blob:")):route.continue_();return
                    if r.method=="POST" and r.url==origin+"/api/authoring":
                        body=r.post_data_json;action=body.get("action")
                        if action in permitted:
                            posts.append(action);requests.append(body)
                            response=route.fetch();raw=response.body();replies.append((action,response.status,raw));route.fulfill(response=response);return
                        if action in ("gallery_list_v1","gallery_item_v1","visual_describe"):route.continue_();return
                    if r.method=="POST" and r.url==origin+"/api/preview" and r.post_data_json.get("execute") is False:route.continue_();return
                    blocked.append((r.method,r.url));route.abort()
                ctx.route("**/*",guard);page.goto(origin+"/#lab")
                for path,key in (("/","html_sha256"),("/studio.js","js_sha256"),("/studio.css","css_sha256")):
                    res=page.request.get(origin+path);assert res.ok and sha(res.body())==assets[key]
                f=lambda k:page.locator("#project-lab-"+k)
                click=lambda k:f(k).click()
                original=(page.locator("#formula").input_value(),page.locator("#inputs").input_value())
                expect(page.locator("#lab")).to_be_visible()
                assert not posts
                click("list");expect(f("choose").locator("option")).to_have_count(2)
                for name,winner,positive,hold,status in (("calibration","calibrated",400,200,"passed"),("maintenance","conservative",38,29,"not_passed")):
                    f("project-list").locator('button[data-project-id="'+name+'"]').click();click("open");expect(f("status")).to_contain_text("без исполнения")
                    doc=json.loads(f("document").input_value());assert doc["id"]==name
                    expect(f("refresh")).to_be_disabled();expect(f("cancel")).to_be_disabled()
                    if name=="maintenance":
                        count=len(posts);click("recover")
                        expect(f("status")).to_contain_text("недоступно")
                        assert posts[count:]==["lab_project_status"]
                        assert requests[-1]["project_id"]=="maintenance" and requests[-1]["job_id"]==0
                        assert not f("report").text_content()
                        expect(f("cancel")).to_be_disabled()

                    assert "lab_project_select" not in posts or name=="maintenance"
                    click("inspect");expect(f("report")).to_contain_text("compile_only",timeout=15000)
                    graph=json.loads(f("report").text_content());assert graph["executed"] is False and len(graph["documents"])==3 and all(d["graph"]["nodes"] and d["inputs"] for d in graph["documents"])
                    before=posts.count("lab_project_verify")
                    click("select");expect(f("report")).to_contain_text("aggregate_native_selection",timeout=15000)
                    result=json.loads(f("report").text_content());assert result["selection"]["winner"]==winner
                    assert next(r["total_score"] for r in result["selection"]["scores"] if r["id"]==winner)==positive
                    assert posts.count("lab_project_verify")==before
                    binding=result["freeze_binding"];native=binding["native"]
                    for k,v in {"freeze-pin":result["freeze_sha256"],"artifact-pin":result["artifact_sha256"],"plan-pin":native["plan_sha256"],"scorer-pin":native["scorer_plan_sha256"],"holdout-id":binding["holdout_id"],"holdout-pin":binding["holdout_sha256"]}.items():f(k).fill(v)
                    n=len(downloads);click("download")
                    for _ in range(200):
                        if len(downloads)==n+2:break
                        page.wait_for_timeout(25)
                    assert len(downloads)==n+2 and {sha(pathlib.Path(x.path()).read_bytes()) for x in downloads[n:]}=={result["freeze_sha256"],result["artifact_sha256"]}
                    f("plan-pin").fill("0"*64);click("verify");expect(f("status")).to_contain_text("Отказ")
                    f("plan-pin").fill(native["plan_sha256"]);click("verify")
                    expect(f("report")).to_contain_text("aggregate_native_verification",timeout=15000)
                    report=json.loads(f("report").text_content());assert report["verification"]["status"]==status and report["verification"]["total_score"]==hold
                    n=len(downloads);click("report-download")
                    for _ in range(100):
                        if len(downloads)==n+1:break
                        page.wait_for_timeout(25)
                    raw=pathlib.Path(downloads[-1].path()).read_bytes()
                    assert len(downloads)==n+1 and any(action=="lab_project_status" and body==raw for action,code,body in replies if code==200)
                    assert json.loads(raw)["job"]["project_id"]==name
                    assert json.loads(raw)["job"]["project_sha256"]==binding["project_sha256"]
                    # Genuine route change drops project scope; no hidden status/re-run.
                    page.locator('[data-studio-nav="editor"]').click()
                    page.locator('[data-studio-nav="lab"]').click()
                    expect(f("report")).to_have_text("")
                    expect(f("refresh")).to_be_disabled();expect(f("cancel")).to_be_disabled()
                    # Only explicit same-project Open + Recover can show the retained job.
                    click("open");expect(f("status")).to_contain_text("без исполнения")
                    click("recover");expect(f("report")).to_contain_text("aggregate_native_verification")

                assert (page.locator("#formula").input_value(),page.locator("#inputs").input_value())==original
                assert not errors and not blocked,(errors,blocked)
                print("PASS two native synthetic domains explicit compile/select/download/verify, exact independent pins and raw receipt downloads, wrong pin refusal, zero Workspace mutation/hidden execution/external requests")
                ctx.close();browser.close()
        finally:
            server.terminate()
            try:server.wait(timeout=10)
            except subprocess.TimeoutExpired:raise AssertionError("owned isolated Studio did not stop")
