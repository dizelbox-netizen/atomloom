"""Actual isolated Chrome acceptance, native execution pending reviewed build."""
import argparse,hashlib,json,pathlib,re,subprocess
from playwright.sync_api import sync_playwright,expect
ap=argparse.ArgumentParser()
ap.add_argument('--binary',required=True);ap.add_argument('--binary-sha256',required=True);ap.add_argument('--tree',required=True)
ap.add_argument('--chrome',default='/Applications/Google Chrome.app/Contents/MacOS/Google Chrome')
args=ap.parse_args();binary=pathlib.Path(args.binary).resolve(strict=True);tree=pathlib.Path(args.tree).resolve(strict=True)
sha=lambda b:hashlib.sha256(b).hexdigest()
assert sha(binary.read_bytes())==args.binary_sha256
ids=['transfer-wave59', 'measurement-wave60', 'systems-wave61', 'causal-wave62']
fixture_pins={'transfer-wave59': ['8167399b38454da7abcf7978d14ebab2f2bcaf3c25630b89d7177d6d1e527a25', '2ad7ea2b1ab8d894a82ee0e35144298de2154056205960a90dd4a9e43611657f', '4244eca8903455c9ec1f0650ee65c84431296a118fca3424216371bd41a00a3d', 'd099b1c7485d1d617f101f9f99b43d2ba0088c7b7238e89ad8ff1b29c4323eb5'], 'measurement-wave60': ['3c7ae2d93e1eaa7315fc7cea05a62b3339776e74e864172a42e0c3a76a1cc4eb', 'f9082fd469f73198441d739ad304e5c4eb22e9aaecceee5a4cbcfcfb642fd24d', '3ecd2c220d99e824f201e2bfe5cb7c2bc1e44d43fc5ec373912667f74771cd4b', '14671d15f681bab6d53614fd2bc14777b352c398e7005ac45cd5c97a65ec7383'], 'systems-wave61': ['c312c0095b51666f2d7d3ddbf94c629b77b86f1f7a673a65773eed8ce374dd3a', 'e5576e56ecb2b46c7b9285bab079dc7436e81431b3c9417f711cf91d39816547', '857948ddaa60ef2111d90dc65ba8280c832d8d5165678ed0fa0c33dd19fc65a8', '150086cae3b6724d9c17e692c7c6c04c50f4aa610d425f6ad294da194fb14135'], 'causal-wave62': ['e86f84c55664f96b14c1e4beacafdc0a3c0b2593fb28e8a82d92d5f68eea1649', 'a2028e7793a33b52019297021ecc49446b675e86fa39a4ac848e10027a6f2a23', '785b158ba747a78ec0064c63c79abd1b888e410d90a6ed8ed01cf9e13a3ce656', '1d1b132152cf6ef30b4ac4ce8bcb9accb9fdfe312afe0fc509c694517460dbc6']}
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
