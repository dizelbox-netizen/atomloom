"""Actual isolated Chrome proof for owner-local native Studio storage mode."""
import argparse, contextlib, hashlib, json, os, re, signal, subprocess, tempfile
from pathlib import Path
from playwright.sync_api import sync_playwright, expect

def main():
    ap=argparse.ArgumentParser()
    ap.add_argument("--binary",type=Path,required=True)
    ap.add_argument("--owned-output",type=Path,required=True)
    args=ap.parse_args()
    root=args.owned_output.resolve();root.mkdir(mode=0o700)
    project=root/"project";registry=root/"registry";project.mkdir(mode=0o700);registry.mkdir(mode=0o700)
    binary=args.binary.resolve(strict=True)
    grants=["project_data.create@1.0.0:dataset","project_data.read@1.0.0:dataset","project_data.stat@1.0.0:dataset","project_data.list@1.0.0:","project_data.replace_cas@1.0.0:dataset"]
    common=[str(binary),"studio","--project-storage","--addr","127.0.0.1:0","--project-root",str(project),"--registry-root",str(registry),"--owner","synthetic-owner"]
    for g in grants:common.extend(["--grant",g])
    @contextlib.contextmanager
    def serve(prior=None):
        argv=common+(["--init-registry","--create-project-data","--register-project","--label","Synthetic Lab"] if prior is None else ["--project-id",prior])
        with subprocess.Popen(argv,cwd=root,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True) as proc:
            try:
                import select
                assert select.select([proc.stdout],[],[],20)[0]
                lines=[proc.stdout.readline().strip() for _ in range(3)]
                origin=lines[0].removeprefix("AtomLoom Studio: ").rstrip("/")
                pid=lines[1].removeprefix("Project ID: ");token=lines[2].removeprefix("Local startup token (secret): ")
                assert re.fullmatch(r"http://127\.0\.0\.1:[0-9]+",origin) and re.fullmatch(r"[a-f0-9]{64}",pid) and re.fullmatch(r"[a-f0-9]{64}",token)
                if prior is not None:assert pid==prior
                yield origin,pid,token
            finally:
                if proc.poll() is None:proc.send_signal(signal.SIGTERM)
                try:proc.wait(timeout=8)
                except subprocess.TimeoutExpired:proc.kill();proc.wait();raise
                assert proc.returncode==0
    report={"runs":[]}
    with sync_playwright() as pw:
        browser=pw.chromium.launch(executable_path="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",headless=True,chromium_sandbox=True,args=["--disable-background-networking","--disable-extensions","--disable-sync","--no-first-run","--no-default-browser-check","--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1"])
        def scenario(origin,pid,token,restart=False):
            ctx=browser.new_context(service_workers="block");page=ctx.new_page();page.set_default_timeout(20000)
            requests=[];external=[];errors=[];unplanned=[]
            def route(r):
                q=r.request
                if not q.url.startswith(origin+"/"):
                    external.append((q.method,q.url.split("?",1)[0]));r.abort();return
                if q.method=="GET":r.continue_();return
                if q.method=="POST" and q.url in (origin+"/api/project-storage",origin+"/api/project-data/storages"):
                    data=q.post_data_json;requests.append((q.url.rsplit("/",1)[-1],data["action"]));r.continue_();return
                if q.method=="POST" and q.url==origin+"/api/preview" and q.post_data_json.get("execute") is False:
                    r.continue_();return
                if q.method=="POST" and q.url==origin+"/api/authoring":
                    # Stock editor initialization only; no effect-enabled APIs.
                    r.continue_();return
                unplanned.append((q.method,q.url));r.abort()
            ctx.route("**/*",route);page.on("pageerror",lambda e:errors.append(str(e)))
            page.on("dialog",lambda d:d.accept())
            page.goto(origin+"/");expect(page.locator("a[href='/project-storage']")).to_be_visible()
            page.locator("a[href='/project-storage']").click()
            expect(page.locator("h1")).to_have_text("Хранилища проектов")
            assert not requests
            loc=lambda k:page.locator("#storage-"+k)
            loc("token").fill(token)
            def click(k,path,action,status=200):
                with page.expect_response(lambda r:r.url==origin+path and r.request.method=="POST" and r.request.post_data_json["action"]==action) as res:loc(k).click()
                assert res.value.status==status,(k,res.value.status,res.value.text())
                return res.value.json()
            session=click("connect","/api/project-storage","session")
            assert session["project_id"]==pid
            def draft(key,values):
                loc("atom").select_option(key);loc("template").click();loc("inputs").fill(json.dumps(values,separators=(",",":"),ensure_ascii=False))
            def review():
                x=click("review","/api/project-storage","inspect")
                assert x["executed"] is False and x["source_sha256"]==hashlib.sha256(loc("formula").input_value().encode()).hexdigest() and x["inputs_sha256"]==hashlib.sha256(loc("inputs").input_value().encode()).hexdigest()
                return x
            def execute():
                x=click("execute","/api/project-storage","execute")
                assert x["executed"] and x["operation_id"]==loc("operation").input_value()
                expect(loc("result")).not_to_be_empty()
                return x["result"]["result"]
            def run(key,values):
                draft(key,values);loc("new-op").click();review();return execute()
            if not restart:
                assert run("project_data.list@1.0.0",{})["objects"]==[]
                draft("project_data.create@1.0.0",{"name":"dataset","format":"json","content":'{"value":9223372036854775807}'})
                loc("new-op").click();r=review();original=loc("inputs").input_value();before=len(requests)
                loc("inputs").fill(original+" ");expect(loc("execute")).to_be_disabled();assert len(requests)==before
                loc("inputs").fill(original);review()
                first=execute();assert first["status"]=="stored" and first["meta"]["revision"]==1
                replay=execute();assert replay==first
                read=run("project_data.read@1.0.0",{"name":"dataset"});assert read["content"]=='{"value":9223372036854775807}'
                stat=run("project_data.stat@1.0.0",{"name":"dataset"});assert stat["meta"]==first["meta"]
                values={"name":"dataset","format":"text","content":"second","prior_revision":1,"prior_sha256":first["meta"]["sha256"]}
                cas=run("project_data.replace_cas@1.0.0",values);assert cas["status"]=="stored" and cas["meta"]["revision"]==2
                stale=run("project_data.replace_cas@1.0.0",values);assert stale["status"]=="stale" and stale["meta"]["revision"]==2
                assert len(run("project_data.list@1.0.0",{})["objects"])==1
                history=click("history","/api/project-data/storages","history");assert len(history["receipts"])==3
            else:
                read=run("project_data.read@1.0.0",{"name":"dataset"});assert read["content"]=="second" and read["meta"]["revision"]==2
                history=click("history","/api/project-data/storages","history");assert len(history["receipts"])==3
            meta=click("meta","/api/project-data/storages","inspect");assert meta["status"]=="online" and meta["metadata"]["objects"]==1
            before=len(requests);page.reload();expect(loc("status")).to_have_text("Нет подключения.");assert len(requests)==before
            assert not external and not errors and not unplanned,(external,errors,unplanned)
            report["runs"].append({"restart":restart,"requests":requests,"history_count":len(history["receipts"]),"no_external":True,"pageerrors":0,"no_auto_reload":True})
            ctx.close()
        with serve() as (origin,pid,token):scenario(origin,pid,token)
        with serve(pid) as (origin,pid2,token):scenario(origin,pid2,token,True)
        browser.close()
    (root/"browser-proof.json").write_text(json.dumps(report,indent=2)+"\n")
    print("Actual Chrome same Studio: explicit owner token and same origin, compile only before run, stale edit disables, create/replay/read MaxInt64/stat/list/CAS/stale/three receipts, separate restart rehydrate/read, reload inert; no external/page errors.")
if __name__=="__main__":main()
