"""Owned isolated native browser acceptance; no external requests."""
import argparse, base64, hashlib, pathlib, re, subprocess
from playwright.sync_api import sync_playwright, expect
ap=argparse.ArgumentParser()
for name in ('binary','binary-sha256','tree','html-sha256'):ap.add_argument('--'+name,required=True)
ap.add_argument('--chrome',default='/Applications/Google Chrome.app/Contents/MacOS/Google Chrome')
a=ap.parse_args();root=pathlib.Path(a.tree).resolve(strict=True);binary=pathlib.Path(a.binary).resolve(strict=True)
sha=lambda raw:hashlib.sha256(raw).hexdigest()
assert sha(binary.read_bytes())==a.binary_sha256
files=root/'examples';budget=files/'budgeted-maintenance-lab';scored=files/'scored-maintenance-lab'
read=lambda path:path.read_bytes()
with subprocess.Popen([str(binary),'studio','--addr','127.0.0.1:0'],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,cwd=root) as server:
  try:
    line=server.stdout.readline().strip();assert re.fullmatch(r'AtomLoom Studio: http://127[.]0[.]0[.]1:[0-9]+/',line),line
    origin=line.split()[-1].rstrip('/');assert not origin.endswith(':7071')
    with sync_playwright() as pw:
      browser=pw.chromium.launch(executable_path=a.chrome,headless=True,chromium_sandbox=True,args=['--disable-background-networking','--disable-extensions','--disable-sync','--no-first-run','--no-default-browser-check','--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1'])
      # Save a real synthetic selection in a separate context. No holdout is selected.
      stock_compile=[]
      def context():
        ctx=browser.new_context(service_workers='block',accept_downloads=True);posts=[];blocked=[]
        def guard(route):
          q=route.request
          if q.url.startswith(origin+'/') and q.method=='GET':route.continue_();return
          if q.url.startswith('blob:') and q.method=='GET':route.continue_();return
          if q.url==origin+'/api/preview' and q.method=='POST' and q.post_data_json.get('execute') is False:
            stock_compile.append(q.post_data_json);print('STOCK compile-only-preview',flush=True);route.continue_();return
          if q.url==origin+'/api/authoring' and q.method=='POST':
            body=q.post_data_json
            if body.get('action') in ['gallery_list_v1','gallery_item_v1','visual_describe','lab_budgeted_experiment_select','lab_budgeted_experiment_reopen','lab_budgeted_experiment_verify']:
              posts.append(body);route.continue_();return
          blocked.append(q.method);route.abort()
        ctx.route('**/*',guard);page=ctx.new_page();page.set_default_timeout(15000)
        page.goto(origin+'/#compose')
        identity=page.request.get(origin+'/api/studio-build').json()
        assert sha(page.request.get(origin+'/').body())==a.html_sha256==identity['html_sha256']
        for asset,key in [('studio.js','js_sha256'),('studio.css','css_sha256')]:
          assert sha(page.request.get(origin+'/'+asset).body())==sha(read(root/'studio/assets'/asset))==identity[key]
        page.locator('#compose-tools').evaluate('(e)=>e.open=true')
        return ctx,page,posts,blocked
      def respond(page,action):
        return page.expect_response(lambda r:r.url==origin+'/api/authoring' and r.request.method=='POST' and r.request.post_data_json.get('action')==action)
      ctx,page,posts,blocked=context()
      page.locator('#lab-budgeted-panel').evaluate('(e)=>e.open=true')
      for name,path in [('spec',budget/'spec.json'),('scorer',scored/'scorer.loom.json'),('validation',scored/'validation.json')]:
        page.locator('#lab-budgeted-'+name).set_input_files(str(path))
      page.locator('#lab-budgeted-spec-pin').fill(sha(read(budget/'spec.json')))
      for i,name in enumerate(['conservative','restrictive']):
        path=scored/(name+'.loom.json')
        page.locator('[data-budgeted-file]').nth(i).set_input_files(str(path))
        page.locator('[data-budgeted-pin]').nth(i).fill(sha(read(path)))
      with respond(page,'lab_budgeted_experiment_select') as response:page.locator('#lab-budgeted-select').click()
      assert response.value.ok
      selection=response.value.json();assert [r['total_score'] for r in selection['selection']['scores']]==[38,31]
      assert selection['selection']['winner']=='conservative'
      artifact=base64.b64decode(selection['artifact_base64'],validate=True);pin=sha(artifact);assert pin==selection['artifact_sha256']
      expect(page.locator('#lab-budgeted-download')).to_be_enabled()
      with page.expect_download() as dl:page.locator('#lab-budgeted-download').click()
      assert dl.value.path().read_bytes()==artifact
      assert not blocked
      ctx.close()
      # Fresh context holds only the saved exact bytes and separately retained pin.
      ctx,page,posts,blocked=context()
      page.locator('#lab-budgeted-resume-panel').evaluate('(e)=>e.open=true')
      f=page.locator('#formula');i=page.locator('#inputs');prior=(f.input_value(),i.input_value())
      field=lambda name:page.locator('#lab-budgeted-resume-'+name)
      relevant=lambda:[p for p in posts if p['action'].startswith('lab_budgeted')]
      expect(field('holdout')).to_be_disabled()
      field('artifact').set_input_files({'name':'artifact.json','mimeType':'application/json','buffer':artifact})
      field('pin').fill('0'*64);field('open').click()
      expect(field('status')).to_contain_text('Не удалось открыть')
      assert relevant()==[]
      field('pin').fill(pin)
      with respond(page,'lab_budgeted_experiment_reopen') as response:field('open').click()
      assert response.value.ok
      data=response.value.json();assert data['identity']['winner']=='conservative' and data['identity']['artifact_sha256']==pin
      assert data['holdout_policy']['minimum_mean']==8
      expect(field('holdout')).to_be_enabled()
      assert set(relevant()[0])=={'action','artifact_base64','expected_artifact'}
      assert len(relevant())==1
      field('holdout').set_input_files({'name':'wrong.json','mimeType':'application/json','buffer':b'wrong'})
      field('verify').click();expect(field('status')).to_contain_text('отклонена')
      assert len(relevant())==1
      holdout=read(budget/'holdout.json');assert sha(holdout)==data['identity']['holdout_sha256']
      field('holdout').set_input_files({'name':'holdout.json','mimeType':'application/json','buffer':holdout})
      assert len(relevant())==1
      with respond(page,'lab_budgeted_experiment_verify') as response:field('verify').click()
      assert response.value.ok
      evaluation=response.value.json()['evaluation'];assert (evaluation['total_score'],evaluation['status'],evaluation['cases'])==(29,'not_passed',4)
      expect(field('evaluation')).to_contain_text('Критерии не пройдены')
      expect(field('evaluation')).to_contain_text('Баллы: 29')
      assert (f.input_value(),i.input_value())==prior
      # Close/reopen in one task must revoke the opened artifact.
      field('panel').evaluate('(e)=>{e.open=false;e.open=true}')
      expect(field('holdout')).to_be_disabled()
      assert len(relevant())==2 and not blocked
      assert len(stock_compile)==2 and all(b.get('execute') is False for b in stock_compile)
      ctx.close();browser.close()
  finally:
    server.terminate();server.wait(timeout=10)
print('Actual fresh Studio budgeted artifact reopen and separate holdout: 38/31 then 29 not_passed; no editor mutation or external traffic.')
