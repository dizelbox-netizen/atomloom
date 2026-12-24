"""Actual isolated Chrome acceptance, native execution pending reviewed build."""
import argparse,hashlib,json,pathlib,re,subprocess
from playwright.sync_api import sync_playwright,expect
ap=argparse.ArgumentParser()
ap.add_argument('--binary',required=True);ap.add_argument('--binary-sha256',required=True);ap.add_argument('--tree',required=True)
ap.add_argument('--chrome',default='/Applications/Google Chrome.app/Contents/MacOS/Google Chrome')
args=ap.parse_args();binary=pathlib.Path(args.binary).resolve(strict=True);tree=pathlib.Path(args.tree).resolve(strict=True)
sha=lambda b:hashlib.sha256(b).hexdigest()
assert sha(binary.read_bytes())==args.binary_sha256
ids=['geometry-wave69', 'ml-wave70', 'text-wave71', 'finance-wave72', 'consistency-wave73', 'decision-wave74']
fixture_pins={'geometry-wave69': ['352a5261e22094434e90bda15419c3ed5f40f6d8d45ae477aba40ac45473579f', '5139db65347cbe40ee6f00590f6e2ac64e9b9f7cf81215cc239c6a99fc65ea93', 'f20ea83cf967cc79200d6efd36886c77c7617a11ada94771742e9e17f5cbd32f', '060e0314ea6dfdeef5e642027177be777e8581c6f3c521015048b63187a7e170'], 'ml-wave70': ['61c5734c71a36777e668e5238ec9a2b422aa7cb5fc290f8e4544078c6afedad1', 'f3cfb25313dd5d5125a5e9b8ed1b3d139c381103aac00070aa6ef7d90d539ed7', 'fa462d282de0136b60ae2fdc2df8feeeee7c561f2967cb848fc3774f59cbbab3', 'ed4ff0e4e760d8acc612be7a6020e166d1d16fca5928b060dc10d81b7389cc15'], 'text-wave71': ['ac961e72d29c3529eeea8b2fccd67e6d6356b28bbf5bc6d5751878955041b39f', 'b7e5097645f74e8fb23afe8daa8dbb60dd80391f10d3f5215b166c4fb1e5794c', 'ac45d72b959d6c5841f43a3689f12f63cb18bd26e3979e9cd90d4fcc6bda4326', 'a878f05c9fc8e6d3a1c8f437fdd8dc9c62810e6efb6e8b529c9364f6c9b417cd'], 'finance-wave72': ['97d2ddd5742e2034e5fb56ed7cb144d618844f374a21fcb6f3fd4d4ea192cf69', 'a9098597df2339fda1fbda9b3196227352e7108440894ca04ca1869c961ad00c', 'f19743590ae70eb1da4c3d6d00fbf557beb37f8e088803d14c5d76b70afba681', '6ba4fb10677cc0bd31bfab144af8ffa7ec1771646c56e625ebd70b0c4fea795d'], 'consistency-wave73': ['965dae0b9a650b6b3c29ab9f2ae2a663d98c213c27404dc1ebaec45bec496598', '2666958db32dbf1d92945e3ab434a0bc980bf492c4da64204fc1c1a12d56d882', 'ff9d76737d8206582c4bf23a460e83665d5ca8dddb7a4272742767aadf956a66', 'bdf2359dcf5dd6bb0803b43a5c550ee2d8bdc4a75b36b1803503718d9e531be2'], 'decision-wave74': ['57957acccc5e7b48bb29db31f063225cf028f707ead6aadb9028b670fe53fe4b', 'ec287d75de228f1f96e5a45cb4800753c5134d7112b23c7873a2ff83a21cc093', '93d454398e843be3bc0065a5084be09f3136d53a7a64f45b3bd9a6f2f6ed1a50', '7e8b32599b3697c4daa3fc8b222a4b6956c245df51c20dafd54ec0e8b9e653ad']}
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
