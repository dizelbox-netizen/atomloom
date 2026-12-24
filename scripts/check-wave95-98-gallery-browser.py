"""Actual isolated Chrome acceptance, native execution pending reviewed build."""
import argparse,hashlib,json,pathlib,re,subprocess
from playwright.sync_api import sync_playwright,expect
ap=argparse.ArgumentParser()
ap.add_argument('--binary',required=True);ap.add_argument('--binary-sha256',required=True);ap.add_argument('--tree',required=True)
ap.add_argument('--chrome',default='/Applications/Google Chrome.app/Contents/MacOS/Google Chrome')
args=ap.parse_args();binary=pathlib.Path(args.binary).resolve(strict=True);tree=pathlib.Path(args.tree).resolve(strict=True)
sha=lambda b:hashlib.sha256(b).hexdigest()
assert sha(binary.read_bytes())==args.binary_sha256
ids=['quantum-wave95', 'combinatorial-wave96', 'collective-wave97', 'hierarchy-wave98']
fixture_pins={'quantum-wave95': ['26a16bbe3caf221658a7062b120479ab1935712586603abc90dd051221da5aa4', 'da762ec77446ed23f64228e8d31434f2cac87df20aa6975978cd33cf35793594', '5dcc356d05fa3a0399a9c2d054a2f5ab2a06f87b9f1733a8d5d30f1191145ae2', '7a13c2514d6534f3724dc00e4569bab3dee13886fd2027f1a28df48e5a973c97'], 'combinatorial-wave96': ['c3165abb748886467e4128f82b609d295d9355255e0814b9cac608509eb8b011', '1c12aa4dc95498299e5cff5206eeb20b933d20cc39e93b519560e9e2565ae0c9', '130e6f8ae5544135003236c6b6d83c34d7494234ae32939594e4323d465538c3', '96dcba69b6968fc30ae0116e735c2fd25fb30214b748a6e67666399912714918'], 'collective-wave97': ['8c20484800394e65992da79478b06b1e1af84580c37b80c356775fb57bd9b711', '8811a4f67b21038db22b1b250957b6919c586145e06ffe377f8b9ce568f702d7', '39583ca59576d3286af2be0492b1ba3c0a92588d06d2d28373d495309f876a36', 'ad769c61bd7366e2344a1a46e7fab50a74a15837578bd918651096198a253cc4'], 'hierarchy-wave98': ['48fc61682176e3dd91519fb4add54ca30bcc477618472709584f0a72653c888c', '596d8e73def16a5e7fc39b82dceda424885b71103a3396a6a73dfc8215714d0c', 'd8d07b6b9f0952cf63dacb065de13e200e7768df82bc5e397cda2e3c3c103a78', '779ae774774d8df82ea686395b45bea5cb7f504c62e4dd5535bef4d36e16fab1']}
def exact(x,y):
    assert type(x)is type(y),(x,y)
    if isinstance(x,dict):
        assert x.keys()==y.keys()
        for k,v in x.items():exact(v,y[k])
    elif isinstance(x,list):
        assert len(x)==len(y)
        for a,b in zip(x,y):exact(a,b)
    else:assert x==y,(x,y)
with subprocess.Popen([str(binary),'studio','--addr','127.0.0.1:0'],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,cwd=tree) as server:
    try:
        line=server.stdout.readline().strip()
        assert re.fullmatch(r'AtomLoom Studio: http://127\.0\.0\.1:\d+/',line),line
        origin=line.split()[-1].rstrip('/');assert not origin.endswith(':7071')
        with sync_playwright() as pw:
            browser=pw.chromium.launch(executable_path=args.chrome,headless=True,chromium_sandbox=True,args=['--disable-background-networking','--disable-extensions','--disable-sync','--no-first-run','--no-default-browser-check','--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1'])
            ctx=browser.new_context(service_workers='block');posts=[];errors=[];blocked=[]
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
                        posts.append((req.url,body));route.continue_();return
                blocked.append('unexpected local request');route.abort()
            ctx.route('**/*',guard);page=ctx.new_page();page.on('pageerror',lambda e:errors.append(str(e)));page.set_default_timeout(15000)
            for index,id in enumerate(ids):
                fx=tree/'examples'/id
                assert [sha((fx/n).read_bytes()) for n in ('formula.loom','formula.json','input.json','expected.json')]==fixture_pins[id]
                source=(fx/'formula.loom').read_text();sample=(fx/'input.json').read_text();authored=json.loads((fx/'formula.json').read_text());expected=json.loads((fx/'expected.json').read_text())
                dirty=f'loom 1; formula dirty_{index}; output n=9223372036854775807;';dirtyinputs='{"unchanged":-9223372036854775808}'
                page.goto(origin+'/#editor');formula=page.locator('#formula');inputs=page.locator('#inputs');formula.fill(dirty);inputs.fill(dirtyinputs)
                page.goto(origin+'/#catalog');search=page.locator('#studio-library-search')
                before_items=sum(b.get('action')=='gallery_item_v1' for _,b in posts);before_runs=sum(b.get('execute') is True for _,b in posts)
                with page.expect_response(lambda r:r.url==origin+'/api/authoring' and r.request.method=='POST' and r.request.post_data_json.get('action')=='gallery_list_v1' and r.request.post_data_json.get('q')==id) as response:search.fill(id)
                res=response.value;assert res.ok;listing=res.json();assert set(listing)=={'items','next_cursor'} and listing['next_cursor'] is None and len(listing['items'])==1
                meta=listing['items'][0];assert set(meta)=={'id','label','kind','description','format'} and meta['id']==id and meta['format']=='loom'
                card=page.locator('#studio-formula-cards article').filter(has=page.get_by_role('heading',name=meta['label'],exact=True));expect(card).to_have_count(1)
                button=card.get_by_role('button',name='Открыть в редакторе: '+meta['label'],exact=True)
                assert sum(b.get('action')=='gallery_item_v1' for _,b in posts)==before_items
                dialogs=[]
                def refuse(d):dialogs.append(d.message);d.dismiss()
                page.once('dialog',refuse);button.click();page.wait_for_timeout(150)
                assert len(dialogs)==1 and formula.input_value()==dirty and inputs.input_value()==dirtyinputs
                assert sum(b.get('action')=='gallery_item_v1' for _,b in posts)==before_items
                page.once('dialog',lambda d:d.accept())
                with page.expect_response(lambda r:r.url==origin+'/api/authoring' and r.request.method=='POST' and r.request.post_data_json.get('action')=='gallery_item_v1' and r.request.post_data_json.get('id')==id) as response:button.click()
                res=response.value;assert res.ok;item=res.json()
                assert set(item)=={'id','formula','inputs','meta'} and item['id']==id and item['formula']==source and item['inputs']==sample
                expect(page.locator('.studio-shell')).to_have_attribute('data-view','editor')
                expect(formula).to_have_value(source);expect(inputs).to_have_value(sample)
                assert sum(b.get('action')=='gallery_item_v1' for _,b in posts)==before_items+1 and sum(b.get('execute') is True for _,b in posts)==before_runs
                # Separate explicit Inspect then separate explicit pure synthetic Preview.
                with page.expect_response(lambda r:r.url==origin+'/api/preview' and r.request.method=='POST' and r.request.post_data_json.get('execute') is False) as response:page.locator('button[value="inspect"]').click()
                ins=response.value.json();assert ins.get('outputs') is None and ins['hash']
                graph=ins['graph'];assert graph['inputs']==authored['inputs']
                steps={s['id']:s for s in graph['steps']};assert set(steps)=={s['id'] for s in authored['steps']}
                for step in authored['steps']:
                    actual=steps[step['id']];assert actual['operation']==step['use'] and actual['effect']=='pure'
                    dependencies={v['ref'][6:] for v in step['with'].values() if v.get('ref','').startswith('steps.')}
                    assert set(actual.get('dependencies') or [])==dependencies
                want_ports={k:steps[v['ref'][6:]]['output'] for k,v in authored['outputs'].items()}
                assert graph['outputs']==want_ports
                page.locator('#preview-trace').check()
                with page.expect_response(lambda r:r.url==origin+'/api/preview' and r.request.method=='POST' and r.request.post_data_json.get('execute') is True) as response:page.locator('button[value="preview"]').click()
                actual=response.value.json();assert actual['hash']==ins['hash'];exact(json.loads(actual['outputs']),expected)
                trace=actual['trace'];assert trace['scope']=='top_level' and len(trace['steps'])==len(steps) and all(s['state']=='completed' for s in trace['steps'])
                assert sum(b.get('execute') is True for _,b in posts)==before_runs+1
                print(id,'exact metadata + dirty decline no hydrate + exact explicit load + typed graph +',len(steps),'explicit synthetic step completions',flush=True)
            assert not blocked and not errors,(blocked,errors)
            ctx.close();browser.close()
    finally:
        if server.poll() is None:server.terminate()
        server.wait(timeout=5)
