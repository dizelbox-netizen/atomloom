"""Actual integrated native universal Lab new-study browser acceptance; owned synthetic inputs only."""
from pathlib import Path
import hashlib,json,subprocess,re,tempfile,os
from playwright.sync_api import sync_playwright,expect
import argparse
ap=argparse.ArgumentParser()
for key in ("binary","binary-sha256","chrome","owned-output"):ap.add_argument("--"+key,required=True)
args=ap.parse_args()
B=Path(args.binary).resolve(strict=True);CH=args.chrome;D=Path(args.owned_output).resolve()
D.mkdir(mode=0o700)
sha=lambda b:hashlib.sha256(b).hexdigest()
assert sha(B.read_bytes())==args.binary_sha256
assets=json.loads(subprocess.check_output([str(B),"studio-assets"],timeout=15))

def form(name,inputs,steps,outputs):
 return json.dumps(dict(schema=1,name=name,inputs=inputs,steps=steps,outputs=outputs),separators=(',',':'))
def step(id,use,**with_):
 return dict(id=id,use=use,**{'with':{k:({'ref':v[1:]} if isinstance(v,str) and v.startswith('$') else {'value':v}) for k,v in with_.items()}})
def scorer(kind,output):
 op='object.get_int64' if kind=='int64' else 'object.get_bool';eq='logic.equal_int64' if kind=='int64' else 'logic.equal_bool'
 return form('score_equal',{'actual':'object','expected':'object'},[step('actual',op+'@1.0.0',object='$inputs.actual',field=output),step('expected',op+'@1.0.0',object='$inputs.expected',field=output),step('same',eq+'@1.0.0',a='$steps.actual',b='$steps.expected'),step('value','logic.choose_object@1.0.0',condition='$steps.same',yes={'v':100},no={'v':0}),step('score','object.get_int64@1.0.0',object='$steps.value',field='v')],{'score':{'ref':'steps.score'}})
def cases(dataset,role,values,expected,output,key):
 rows=[dict(id=f'{role}-case{i}',group=f'{role}-group{i}',as_of_unix=(10+i if role=='validation' else 110+i),input={key:v},expected={output:x}) for i,(v,x) in enumerate(zip(values,expected))]
 return json.dumps(dict(schema=1,dataset=dataset,revision='v1',split=role,cases=rows),separators=(',',':')).encode()
def payload(name,b):return dict(name=name,mimeType='application/json',buffer=b)
reports=[]
with tempfile.TemporaryDirectory(prefix='universal-lab-diagnostic-') as tmp:
 env=dict(os.environ,HOME=tmp,TMPDIR=tmp,PYTHONDONTWRITEBYTECODE='1')
 with subprocess.Popen([str(B),'studio','--addr','127.0.0.1:0'],cwd=tmp,env=env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True) as server:
  try:
   line=server.stdout.readline().strip();assert re.fullmatch(r'AtomLoom Studio: http://127\.0\.0\.1:\d+/',line);origin=line.split()[-1].rstrip('/')
   with sync_playwright() as pw:
    browser=pw.chromium.launch(executable_path=CH,headless=True,chromium_sandbox=True,args=['--disable-background-networking','--disable-extensions','--disable-sync','--no-first-run','--no-default-browser-check','--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1'])
    for index,(name,kind,key,output,validation,expectedv,held,expectedh,grid,no_selection,viewport) in enumerate([
     ('packing','int64','n','prediction',[10,20],[13,23],[30,40],[33,43],True,False,{'width':1440,'height':900}),
     ('quality','bool','x','alert',[7,4],[True,False],[8,3],[True,False],False,False,{'width':390,'height':844}),
     ('no-eligible','int64','n','prediction',[10,20],[99,99],[30,40],[99,99],False,True,{'width':1200,'height':900})]):
     ctx=browser.new_context(service_workers='block',viewport=viewport,accept_downloads=True);page=ctx.new_page();page.set_default_timeout(20000)
     posts=[];blocked=[];errors=[];actual=[];page.on('pageerror',lambda e:errors.append(str(e)))
     def route(r):
      q=r.request
      if not(q.url.startswith(origin+'/') or q.url.startswith('blob:')):blocked.append('external');r.abort();return
      if q.method=='GET':r.continue_();return
      if q.method=='POST' and q.url in (origin+'/api/authoring',origin+'/api/preview'):
       b=q.post_data_json
       if q.url.endswith('/api/preview') and b.get('execute') is not False:blocked.append('unexpected execute');r.abort();return
       posts.append(b);u=r.fetch();raw=u.body();actual.append((b.get('action','preview'),u.status,raw));r.fulfill(response=u);return
      blocked.append('unexpected');r.abort()
     ctx.route('**/*',route);page.goto(origin+'/#lab')
     for path,keyhash in (("/","html_sha256"),("/studio.js","js_sha256"),("/studio.css","css_sha256")):
      response=page.request.get(origin+path);assert response.ok and sha(response.body())==assets[keyhash];f=lambda n:page.locator('#project-lab-'+n);w=lambda n:f('w-'+n)
     expect(f('new')).to_be_visible();assert not posts
     original=(page.locator('#formula').input_value(),page.locator('#inputs').input_value())
     f('new').focus();f('new').press('Enter');expect(w('title')).to_be_focused()
     v=cases(name,'validation',validation,expectedv,output,key);h=cases(name,'holdout',held,expectedh,output,key)
     for k,x in {'title':name+' synthetic study','id':name,'dataset':name,'revision':'v1','validation-id':name+'-v','validation-pin':sha(v),'holdout-id':name+'-h','holdout-pin':sha(h),'cutoff':'1970-01-01T00:01:40'}.items():w(k).fill(x)
     w('validation-file').set_input_files(payload('validation.json',v));w('register-validation').click();expect(w('status')).to_contain_text('Проверочные данные зарегистрированы')
     w('register-holdout').click();expect(w('status')).to_contain_text('только метаданные');assert posts[-1]['data_base64']==''
     w('next').focus();w('next').press('Enter')
     if grid:
      s=form('pack',{'n':'int64'},[step('add1','integer.add@1.0.0',left='$inputs.n',right=1),step('add2','integer.add@1.0.0',left='$steps.add1',right=2)],{'prediction':{'ref':'steps.add2'}})
      w('formula').fill(s);page.locator('#project-lab-w-grid-slots').locator('xpath=ancestor::details').locator('summary').click();w('grid-slots').click();expect(w('status')).to_contain_text('Допустимых литералов: 2')
      w('axis-a').select_option('0');w('axis-b').select_option('1');w('values-a').fill('1,3');w('values-b').fill('2,4');w('grid-generate').click();expect(w('status')).to_contain_text('Сетка скомпилирована');expect(w('candidates').locator('button')).to_have_count(4)
     else:
      for i,p in enumerate((5,10) if kind=='bool' else (1,2)):
       op='logic.greater@1.0.0' if kind=='bool' else 'integer.add@1.0.0';args={'a':'$inputs.x','b':p} if kind=='bool' else {'left':'$inputs.n','right':p}
       w('candidate-id').fill('variant'+str(i+1));w('formula').fill(form('candidate', {key:'int64'},[step(output,op,**args)],{output:{'ref':'steps.'+output}}));w('add-candidate').click();expect(w('status')).to_contain_text('скомпилирован без выполнения')
      expect(w('candidates').locator('button')).to_have_count(2)
     w('next').click();w('description').fill('Synthetic declared expected output equality');w('scorer').fill(scorer(kind,output));w('inspect-scorer').click();expect(w('status')).to_contain_text('Критерий проверен');w('validation-floor').fill('100');w('holdout-floor').fill('100');w('next').click();w('build').click();expect(w('status')).to_contain_text('Проект собран')
     raw=w('document').input_value().encode();d=json.loads(raw);assert d['id']==name and len(d['candidates'])==(4 if grid else 2);expect(w('digest')).to_contain_text(sha(raw))
     assert not any(b.get('action') in ('lab_project_select','lab_project_verify') for b in posts)
     w('register').click();expect(w('status')).to_contain_text('зарегистрирован без запуска')
     f('wizard-close').click();f('list').click();expect(f('choose').locator('option[value="'+name+'"]')).to_have_count(1);f('project-list').locator('button[data-project-id="'+name+'"]').click();f('open').click();expect(f('status')).to_contain_text('без исполнения')
     f('inspect').click();expect(f('result-summary')).to_contain_text('Структура проверена')
     f('select').click();expect(f('report')).to_contain_text('aggregate_native_selection')
     result=json.loads(f('report').text_content());assert result['selection']['status']==('no_selection' if no_selection else 'selected')
     page.screenshot(path=str(D/(name+"-selection.png")),full_page=True)
     if no_selection:
      expect(f('result-summary')).to_contain_text('Нет подходящего варианта');assert not any(b.get('action')=='lab_project_verify' for b in posts)
     else:
      binding=result['freeze_binding'];native=binding['native'];assert result['selection']['winner']
      for k,x in {'freeze-pin':result['freeze_sha256'],'artifact-pin':result['artifact_sha256'],'plan-pin':native['plan_sha256'],'scorer-pin':native['scorer_plan_sha256'],'holdout-id':binding['holdout_id'],'holdout-pin':binding['holdout_sha256']}.items():f(k).fill(x)
      assert not any(b.get('action')=='lab_project_verify' for b in posts)
      f('holdout-file').set_input_files(payload('holdout.json',h));f('verify').click();expect(f('result-summary')).to_contain_text('Независимая проверка пройдена');report=json.loads(f('report').text_content());assert report['verification']['status']=='passed'
     with page.expect_download() as downloaded:f("report-download").click()
     receipt=Path(downloaded.value.path()).read_bytes();assert any(action=="lab_project_status" and code==200 and raw==receipt for action,code,raw in actual)
     (D/(name+"-exact-native-job-receipt.json")).write_bytes(receipt)
     assert page.evaluate('document.documentElement.scrollWidth <= innerWidth+1')
     if viewport['width']==390:assert page.locator('#project-lab-result-table').evaluate('el=>el.scrollWidth<=el.clientWidth+1')
     assert not f('holdout-details').evaluate('el=>el.open')
     assert (page.locator('#formula').input_value(),page.locator('#inputs').input_value())==original and not errors and not blocked,(errors,blocked)
     page.screenshot(path=str(D/(name+'-diagnostic.png')),full_page=True)
     reports.append(dict(name=name,status=result['selection']['status'],project_sha256=sha(raw),actual_responses=[dict(action=action,status=code,sha256=sha(b)) for action,code,b in actual],holdout_posted=any(b.get('action')=='lab_project_verify' for b in posts),viewport=viewport))
     (D/(name+'-diagnostic-project.json')).write_bytes(raw)
     (D/(name+'-diagnostic-selection.json')).write_text(json.dumps(result,indent=2)+'\n')
     if not no_selection:(D/(name+'-diagnostic-verification.json')).write_text(json.dumps(report,indent=2)+'\n')
     print(name,'actual integrated native UI passed',flush=True);ctx.close()
    browser.close()
   (D/'diagnostic-receipts.json').write_text(json.dumps(reports,indent=2)+'\n')
  finally:
   if server.poll() is None:server.terminate()
   server.wait(timeout=5)
