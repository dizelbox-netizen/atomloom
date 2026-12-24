"""Actual isolated Chrome acceptance, native execution pending reviewed build."""
import argparse,hashlib,json,pathlib,re,subprocess
from playwright.sync_api import sync_playwright,expect
ap=argparse.ArgumentParser()
ap.add_argument('--binary',required=True);ap.add_argument('--binary-sha256',required=True);ap.add_argument('--tree',required=True)
ap.add_argument('--chrome',default='/Applications/Google Chrome.app/Contents/MacOS/Google Chrome')
args=ap.parse_args();binary=pathlib.Path(args.binary).resolve(strict=True);tree=pathlib.Path(args.tree).resolve(strict=True)
sha=lambda b:hashlib.sha256(b).hexdigest()
assert sha(binary.read_bytes())==args.binary_sha256
ids=['storage-wave99', 'spatial-cad-wave100', 'privacy-wave101', 'formal-wave102']
fixture_pins={'storage-wave99': ['1dc30ecd350364800ed88a53afe6de5dbd2786aad6a4c8309be94122ce8fb325', 'a228e57f9d28f7a01c4f52bd0e805fed92a843c028d839f5abbd053d128a35ce', '1ab1a54ba65194dacb94b513fa4279afc375e0252896011fc7021e9c0940ad8e', '1c11dbbfbddc6cbbd76c2ad1eb75fcc442cd590269ec2a69d5c84b7671762e20'], 'spatial-cad-wave100': ['8030f0e18ca1e5ebd33f7f3a6aca23b1a8b44d06a21237e37b66710e433ec47b', 'a484cbdfbe8f66d1fe4c131ccbcf2549a23071aaaa8b88f101f1745903953758', '86d8bea0331ff38b74214722c45ada7c444557e18412e08201bc48b96e46871d', 'af2b5bca005b3b12421c310a5fd6e9721cfbb15bdaa989ed7c9193f422a7d343'], 'privacy-wave101': ['c7d506486c54d3d6e6f479035afb1ff6e3706e6ae4707b29f606b1700861a6b6', 'f6f0e9beacf75fc304717c74002bd7df7479f237e3dc50e2d9b572a8abeb5f57', 'e77d1a7d923b8d670038c2109476a02cab4f6b70d86a931968cce6e4967de323', '9e7c71a1fd4113b0e04bbd1f3ab0a9f29ceaafe0512b10469801373bf7425eb5'], 'formal-wave102': ['a159d5d2dfd0ec87546f595bb2408c8f8103b6a41ca9356f678e5a09b8735190', 'f5e8815766d3fc90b534d4815089c70f2e4e7d3c0521fa04bdae68cc35e9b8df', 'f8410dd23b086b752cdbedcfa481b7f6d8a54dd217d97d8196b6b20058fcadb1', '7d4e277c25255018f83dfb940ef2add45a7008f08b0c21f56e4fea563cb6ac05']}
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
