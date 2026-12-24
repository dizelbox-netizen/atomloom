"""Actual isolated Chrome acceptance. Run only against a reviewed native binary."""
import argparse,hashlib,json,pathlib,re,subprocess
from playwright.sync_api import sync_playwright,expect
ap=argparse.ArgumentParser()
ap.add_argument('--binary',required=True);ap.add_argument('--binary-sha256',required=True);ap.add_argument('--tree',required=True)
ap.add_argument('--html-sha256',required=True)
ap.add_argument('--chrome',default='/Applications/Google Chrome.app/Contents/MacOS/Google Chrome')
args=ap.parse_args();binary=pathlib.Path(args.binary).resolve(strict=True);tree=pathlib.Path(args.tree).resolve(strict=True)
sha=lambda b:hashlib.sha256(b).hexdigest()
assert sha(binary.read_bytes())==args.binary_sha256
source='''loom 1; formula structured_example;
input rows: records;
input arr: array;
input obj: object;
input missing: null;
input count: int64;
input flag: bool;
input note: string;
input price: money;
let total = integer.add@1.0.0(left=$inputs.count,right=1);
output result=$steps.total;
output saved_count=$inputs.count;
output saved_rows=$inputs.rows;
output saved_arr=$inputs.arr;
output saved_obj=$inputs.obj;
output saved_null=$inputs.missing;
output saved_note=$inputs.note;
output saved_price=$inputs.price;
output saved_flag=$inputs.flag;'''
original={'rows':[{'max':9223372036854775807,'low':-9223372036854775808,'nil':None,'text':'😃\r\n"\\'}],'arr':[-9223372036854775808,{'max':9223372036854775807,'nil':None},False],'obj':{'nested':{'zero':0,'str':'<>&\x00'},'empty':[]},'missing':None,'count':7,'flag':False,'note':'\r\n\tquoted " \\','price':{'currency':'RUB','minor':9223372036854775807}}
sample=json.dumps(original,separators=(',',':'),ensure_ascii=True)
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k,v in a.items():exact(v,b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def post_action(response,action):
    return response.request.method=='POST' and response.url==origin+'/api/preview' and response.request.post_data_json.get('sample_fragments',{}).get('action')==action
with subprocess.Popen([str(binary),'studio','--addr','127.0.0.1:0'],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,cwd=tree) as server:
    try:
        line=server.stdout.readline().strip();assert re.fullmatch(r'AtomLoom Studio: http://127\.0\.0\.1:\d+/',line),line
        origin=line.split()[-1].rstrip('/');assert not origin.endswith(':7071')
        with sync_playwright() as pw:
            browser=pw.chromium.launch(executable_path=args.chrome,headless=True,chromium_sandbox=True,args=['--disable-background-networking','--disable-extensions','--disable-sync','--no-first-run','--no-default-browser-check','--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1'])
            ctx=browser.new_context(service_workers='block');posts=[];errors=[];blocked=[];stale={'armed':False,'actual':None}
            page=ctx.new_page();page.on('pageerror',lambda e:errors.append(str(e)));page.set_default_timeout(15000)
            def guard(route):
                req=route.request
                if not (req.url.startswith(origin+'/') or req.url.startswith('blob:')):
                    blocked.append(req.method);route.abort();return
                if req.method=='GET':route.continue_();return
                if req.method=='POST':
                    body=req.post_data_json
                    if req.url==origin+'/api/authoring' and body.get('action') in ('gallery_list_v1','gallery_item_v1','visual_describe'):
                        posts.append((req.url,body));route.continue_();return
                    if req.url==origin+'/api/preview' and isinstance(body.get('execute'),bool):
                        posts.append((req.url,body))
                        if stale['armed'] and body.get('sample_fragments',{}).get('action')=='recompose':
                            stale['armed']=False
                            # Fetch actual native response, then edit and revert the field before
                            # delivery. Any resulting stale response must not confirm or apply.
                            native=route.fetch();assert native.status==200
                            stale['actual']=native.json()
                            page.evaluate('''() => {
                              const label=[...document.querySelectorAll('#sample-fields label')].find(e=>e.textContent==='Sample count (int64, JSON fragment)');
                              const f=document.getElementById(label.htmlFor),before=f.value;
                              f.value='9';f.dispatchEvent(new Event('input',{bubbles:true}));
                              f.value=before;f.dispatchEvent(new Event('input',{bubbles:true}));
                            }''')
                            try:route.fulfill(response=native)
                            except Exception:pass # browser already aborted the stale request
                            return
                        route.continue_();return
                blocked.append('unexpected local request');route.abort()
            ctx.route('**/*',guard)
            page.goto(origin+'/#editor')
            # Served HTML includes the stock bootstrap, so pin its rendered
            # digest independently; JS/CSS are exact untransformed assets.
            identity=page.request.get(origin+'/api/studio-build').json()
            html=page.request.get(origin+'/');assert html.ok
            assert sha(html.body())==args.html_sha256==identity['html_sha256']
            for path,asset,key in [('/studio.js','studio.js','js_sha256'),('/studio.css','studio.css','css_sha256')]:
                response=page.request.get(origin+path);assert response.ok
                assert sha(response.body())==sha((tree/'studio/assets'/asset).read_bytes())==identity[key],asset
            formula=page.locator('#formula');inputs=page.locator('#inputs')
            formula.fill(source);inputs.fill(sample)
            with page.expect_response(lambda r:r.url==origin+'/api/preview' and r.request.post_data_json.get('contract') is True) as response:
                page.locator('button[value="inspect"]').click()
            ins=response.value.json();assert 'outputs' not in ins and ins['hash'];plan=ins['hash']
            assert sum(b.get('execute') is True for _,b in posts)==0
            page.locator('#sample-builder summary').click()
            with page.expect_response(lambda r:post_action(r,'load')) as response:page.locator('#sample-load').click()
            res=response.value;assert res.ok;data=res.json()
            assert data['source_sha256']==sha(source.encode()) and data['sample_sha256']==sha(sample.encode()) and data['plan_hash']==plan
            assert set(data['fields'])==set(original)
            controls={}
            for k,row in data['fields'].items():
                exact(json.loads(row['json']),original[k])
                f=page.get_by_label('Sample '+k+' ('+row['kind']+', JSON fragment)',exact=True);controls[k]=f
                expect(f).to_have_value(row['json'])
            status=page.locator('#sample-builder-status');err=page.locator('#sample-builder-error');apply=page.locator('#sample-apply')
            expect(status).to_contain_text('No steps ran')
            assert inputs.input_value()==sample and formula.input_value()==source
            # Malformed changed nested fragment cannot mutate sample or prompt.
            controls['rows'].fill('[{"v":1,"v":2}]')
            with page.expect_response(lambda r:post_action(r,'recompose')) as response:apply.click()
            assert response.value.status==422
            expect(err).to_be_visible();assert inputs.input_value()==sample and formula.input_value()==source
            controls['rows'].fill(data['fields']['rows']['json']);controls['count'].fill('9007199254740993')
            # Exact candidate validation followed by declined replacement.
            dialogs=[]
            def decline(d):dialogs.append(d.message);d.dismiss()
            page.once('dialog',decline)
            with page.expect_response(lambda r:post_action(r,'recompose')) as response:apply.click()
            assert response.value.ok;reply=response.value.json()
            candidate=json.loads(reply['candidate_json']);expected=dict(original,count=9007199254740993);exact(candidate,expected)
            assert reply['candidate_sha256']==sha(reply['candidate_json'].encode())
            expect(status).to_contain_text('Apply declined')
            assert len(dialogs)==1 and inputs.input_value()==sample and formula.input_value()==source and controls['count'].input_value()=='9007199254740993'
            # Changed-and-reverted field during real native network response: no apply.
            count_before=len(dialogs);page.on('dialog',decline);stale['armed']=True;apply.click()
            expect(status).to_contain_text('pending validation was discarded')
            assert stale['actual']['status']=='recomposed' and len(dialogs)==count_before
            assert inputs.input_value()==sample and formula.input_value()==source and controls['count'].input_value()=='9007199254740993'
            page.remove_listener('dialog',decline)
            # Raw editor change+revert invalidates the previous sample pin and
            # prevents any recompose request until the explicit reload.
            inputs.fill(sample+' ');inputs.fill(sample);expect(apply).to_be_disabled()
            reload_count=sum(b.get('sample_fragments',{}).get('action')=='load' for _,b in posts)
            page.once('dialog',decline);page.locator('#sample-load').click()
            assert inputs.input_value()==sample and controls['count'].input_value()=='9007199254740993'
            assert sum(b.get('sample_fragments',{}).get('action')=='load' for _,b in posts)==reload_count
            page.once('dialog',lambda d:d.accept())
            with page.expect_response(lambda r:post_action(r,'load')) as response:page.locator('#sample-load').click()
            assert response.value.ok
            expect(status).to_contain_text('Structured fields loaded')
            controls['count'].fill('9007199254740993')
            page.once('dialog',lambda d:d.accept())
            with page.expect_response(lambda r:post_action(r,'recompose')) as response:apply.click()
            assert response.value.ok;reply=response.value.json()
            expect(inputs).to_have_value(reply['candidate_json'])
            expect(status).to_contain_text('No steps ran')
            assert formula.input_value()==source
            exact(json.loads(inputs.input_value()),expected)
            assert sum(b.get('execute') is True for _,b in posts)==0
            # Deliberate ordinary preview executes only once, preserving all
            # exact nested integer values and other unchanged sample ports.
            with page.expect_response(lambda r:r.url==origin+'/api/preview' and r.request.post_data_json.get('execute') is True) as response:
                page.locator('button[value="preview"]').click()
            result=response.value.json();assert result['hash']==plan
            want={'result':9007199254740994,'saved_count':9007199254740993,'saved_rows':original['rows'],'saved_arr':original['arr'],'saved_obj':original['obj'],'saved_null':None,'saved_note':original['note'],'saved_price':original['price'],'saved_flag':False}
            exact(json.loads(result['outputs']),want)
            # Assert the displayed numeric tokens, exact selected text and
            # downloaded JSON bytes, without JS Number conversion.
            result_text=result['outputs']
            shown=page.locator('#result')
            expect(shown).to_be_visible();assert shown.text_content()==result_text
            for token in ('9007199254740993','9007199254740994','9223372036854775807','-9223372036854775808'):
                assert token in shown.text_content()
            page.locator('#select-preview').click()
            assert page.evaluate("document.getSelection().toString()")==result_text
            with page.expect_download() as downloaded:page.locator('#download-preview').click()
            artifact=downloaded.value
            assert artifact.suggested_filename=='atomloom-preview-result.json'
            assert pathlib.Path(artifact.path()).read_bytes()==result_text.encode('utf-8')
            assert sum(b.get('execute') is True for _,b in posts)==1
            # Second owned real stock research fixture: edit only its array
            # weights, and verify a changed mathematical output after a
            # separate explicit Preview; every other branch stays exact.
            fixture=tree/'examples/sampling-wave82'
            pins=['3b51b57528344b8f0cd21944d2d1507e3f92ce611a7aa73a4b4ff83ff9bd2652','ca781e179fa8b45a8c86d9025b558539509c67d77dabc9fb65f4c1b817d8ef94','32653f5ede287d2d0cb7b2aef0a46908982b0a65476f5408ff6bde0de62dd578']
            assert [sha((fixture/n).read_bytes()) for n in ('formula.loom','input.json','expected.json')]==pins
            research_source=(fixture/'formula.loom').read_text();research_sample=(fixture/'input.json').read_text()
            research_expected=json.loads((fixture/'expected.json').read_text())
            formula.fill(research_source);inputs.fill(research_sample)
            with page.expect_response(lambda r:r.url==origin+'/api/preview' and r.request.post_data_json.get('contract') is True) as response:
                page.locator('button[value="inspect"]').click()
            research_plan=response.value.json()['hash']
            if not page.locator('#sample-builder').evaluate('(e)=>e.open'):page.locator('#sample-builder summary').click()
            with page.expect_response(lambda r:post_action(r,'load')) as response:page.locator('#sample-load').click()
            assert response.value.ok;expect(status).to_contain_text('Structured fields loaded')
            page.get_by_label('Sample rejective_weights (array, JSON fragment)',exact=True).fill('[1,1,1]')
            page.once('dialog',lambda d:d.accept())
            with page.expect_response(lambda r:post_action(r,'recompose')) as response:apply.click()
            assert response.value.ok;candidate=response.value.json()['candidate_json'];expect(inputs).to_have_value(candidate)
            changed=json.loads(research_sample);changed['rejective_weights']=[1,1,1];exact(json.loads(candidate),changed)
            assert sum(b.get('execute') is True for _,b in posts)==1
            research_expected['rejective']={'first':['2/3']*3,'joint':[['2/3' if i==j else '1/3' for j in range(3)] for i in range(3)]}
            with page.expect_response(lambda r:r.url==origin+'/api/preview' and r.request.post_data_json.get('execute') is True) as response:
                page.locator('button[value="preview"]').click()
            research_result=response.value.json();assert research_result['hash']==research_plan
            exact(json.loads(research_result['outputs']),research_expected)
            assert sum(b.get('execute') is True for _,b in posts)==2
            assert not blocked and not errors,(blocked,errors)
            print("PASS exact mixed fragments, malformed refusal, decline/stale no mutation, deliberate apply, exact output/download, separate explicit synthetic and sampling lab Previews",flush=True)
            ctx.close();browser.close()
    finally:
        if server.poll() is None:server.terminate()
        server.wait(timeout=5)
