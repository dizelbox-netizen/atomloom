"""Actual isolated Chrome acceptance, native execution pending reviewed build."""
import argparse,hashlib,json,pathlib,re,subprocess
from playwright.sync_api import sync_playwright,expect
ap=argparse.ArgumentParser()
ap.add_argument('--binary',required=True);ap.add_argument('--binary-sha256',required=True);ap.add_argument('--tree',required=True)
ap.add_argument('--chrome',default='/Applications/Google Chrome.app/Contents/MacOS/Google Chrome')
args=ap.parse_args();binary=pathlib.Path(args.binary).resolve(strict=True);tree=pathlib.Path(args.tree).resolve(strict=True)
sha=lambda b:hashlib.sha256(b).hexdigest()
assert sha(binary.read_bytes())==args.binary_sha256
ids=['raster-science-wave75', 'science-wave76', 'worksheet-wave77', 'mining-wave78', 'logistics-wave79', 'robust-wave80', 'synthetic-evidence-audit-lab']
fixture_pins={'raster-science-wave75': ['69be1edbe832c52eb314779669e400706893636cd7387654222c275ea7c5dfef', '118280e00d4fa0880050260cd3f195ed42a5159bfdf949e184f7c0d6f9d843e9', '874966bf50ef18f3d8499145ab7db46ab3b0a22bcf1a1c6ada56ecf4184cd414', '6f529c8d3478e29ef9264003f86742d643aeda2a7b40d6f42bdac11be9c7d230'], 'science-wave76': ['86b67c0039c8fe599247e81f47c82c6a8021f59812f9c3b0af501905bfbabb58', 'dfbe3dbc00b4f6beb5c7d7fe8ddf1aa93069a7df1663ba1aaed2eb8c83680c01', '7a3351ac4c481d473bae2c07854c149919532e34ca20f633978d1b680ad44036', 'eff9d3b7f2b583bbeee46a7bc23b56492b00c56238e2830cb9522dbdba3a2724'], 'worksheet-wave77': ['f78a243ce861c3f0fe0591271208351aae48499644f7bf1de7e6bc227b253bc7', '7f85965d972b6230a3d789f20ae111cf0a2891f9f36e4901b91b51338a8c4b9c', '7829f65f61422591d7aef3075ece549fe868a2e20e869f9f9432ff940f73cd54', 'e1285472a4670e16d73ef7768b9f84a2cccb4703271a6d983d28a606ab14c20c'], 'mining-wave78': ['74e961800f50309e2e935ac516cd51e20b4a051efb4932599aa74b0face5b30e', '94701464391bc8204b18ebac3469ea4618ae749aaa9175d50a3d6b36f346f629', '7b4c76a3edc25d5027dda30dc8238db1f2c40b12976ef5918fc4ef8645b8c4b8', 'edd3e7202163b00b104d09120679073db497bee0aa900ba0109f3b22b88c0487'], 'logistics-wave79': ['48ee21b5cbecb07c17329e30d2d1781ef999a8df6d7b541cc8018687c2e250ff', '1f471e3525f861b1f4b9618943160d1c29ccb3d32ea18fb2cedce405f60fa5fd', '0959dc9c661f5a8759c6bcdbf3d12972d6d79aec7b06376298b42bb1ec3f542c', '709521f9bf985b17ce6f95e7cb39e965137da7edee602b5d0a182db11088752e'], 'robust-wave80': ['df142b7540cc10f0e6ea4861516dba4037313d8d7612ec2c3778f80de587b817', 'f4d632c35be2394c25c359cc0ffb97c785c084996723117c809351c3f5fc78d5', 'a902e02b257a207dcd87cde6dd81a694b837eba4841fef677e054cc30397b816', '7c58d760aa9d8d3fd43d5c70d93577a5db8678eb12cdf46afe6d59ef35e1521a'], 'synthetic-evidence-audit-lab': ['4af35ac53f11f7bf9e40d8b3c4454443e381099b2bf997aff7e11855a04a6ab9', '1a541f9adc00b137056e8086b63d78dc5f3d9e1d7d526873d822bfe11bbe77bb', '64d2c02564b12bc8a9c78b526c2281d4fea00c9784acda71d57b628bc11b29f9', 'a8a515116d6bb725492e795c5b345ac1eb2bb8233be6c818b7cea6af627c6b59']}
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
