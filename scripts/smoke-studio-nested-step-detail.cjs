const assert=require("node:assert/strict"), fs=require("node:fs"), vm=require("node:vm");
const source=fs.readFileSync(process.argv[2]??require("node:path").join(__dirname,"studio.js"),"utf8");
const span=(a,b)=>source.slice(source.indexOf(a),source.indexOf(b));
class Element {
  constructor(){this.children=[];this.hidden=false;this.isConnected=true;this.textContent="";}
  append(...nodes){this.children.push(...nodes);}
  setAttribute(){}
  addEventListener(_,fn){this.click=fn;}
}
const def="local.detail@1.0.0";
const sample='{"a":-9223372036854775808,"b":9223372036854775807}';
const editor='loom 1;\n# owned smoke';
const location={hash:"#compose",href:"http://127.0.0.1:7071/#compose"};
const handlers=[];
const window={setTimeout,clearTimeout,addEventListener:(type,fn)=>{assert.equal(type,"hashchange"); handlers.push(fn);}};
const posts=[]; const targetURL="http://127.0.0.1:7071/api/preview";
let delegate;
const fetch=async (url,options)=>{
  assert.equal(url,"/api/preview"); assert.equal(options.method,"POST");
  assert.equal(options.credentials,"same-origin"); assert.equal(options.redirect,"error");
  posts.push(JSON.parse(options.body)); return delegate(posts.at(-1),options);
};
const context=vm.createContext({document:{createElement:()=>new Element(),createElementDummy:Element},Blob,TextEncoder,TextDecoder,AbortController,
  URL,crypto:require("node:crypto").webcrypto,window,location,fetch,inputs:{value:sample},formula:{value:editor},selector:{value:def}});
vm.runInContext([
  "let visualCallTrail=[],visualData=null,visualTicket=0,visualTransformEpoch=0,revision=0,kirovMode=false,localDocumentStaged=false,controller=null;",
  "let clearDefinitionDraft=()=>{};",
  "const PREVIEW_WAIT_MS=1000,INPUT_LIMIT=524288,FORMULA_LIMIT=262144,REQUEST_LIMIT=1048576;",
  `const el = key => key === "visual-loom-section" ? selector : new document.createElementDummy();`,
  span("function galleryFields","function galleryText"),span("function uniqueCaptureJSON","const historyChanges ="),
  span("function visualButton","async function visualRequest"),span("function exactVisualPin","function visualStepRemoval"),
  span("function clearVisualCallTrail()","function clearVisualBlocks()"),
  source.slice(source.lastIndexOf('window.addEventListener("hashchange", () => {',source.indexOf("let nestedDetailRun")),source.indexOf("let nestedDetailRun")),
  span("let nestedDetailRun","let clearDefinitionDraft"),
].join("\n"),context);
const execute=code=>vm.runInContext(code,context);
const queuedAwayAndReturn=()=>{
  assert.equal(location.hash,"#compose");
  for (const route of ["#editor","#compose"]) for (const handler of handlers) handler({newURL:"http://127.0.0.1:7071/"+route});
};
const navigation=(id,role="call",section="",control=undefined,parallelDetail=false)=>{
  Object.assign(context,{frame:{source:editor,profile:false,section,hash:"a".repeat(64),step:id,role,target:def,control,parallelDetail}});
  return execute(`clearNestedDetail(); visualTicket++;
    constStep={id:"result",implementation:"native",effect:"pure"};
    visualData={section:frame.target,sections:[frame.target],hash:"b".repeat(64),graph:{steps:[constStep]}};
    visualCallTrail=[frame];
    visualNestedDetail(visualData,{name:"result",role:"step"},formula.value,constStep)`);
};
const shown=x=>({status:"shown",json:x});
const raw=(p,args,result)=>{const {call_id,id,section,role}=p.nested_step_detail;
  return JSON.stringify({nested_step_detail:{call_id,id,section,args,result,...(role===undefined ? {} : {role})}});};
const response=s=>{const r=new Response(s); Object.defineProperty(r,"url",{value:targetURL}); return r;};
const display=g=>g.children[3].children.filter((_,i)=>i%2).map(el=>el.textContent);
const start=g=>g.children[1].click();
const toggle=g=>g.children[3].children[4];
function switchView(group, before, after) {
  const count=posts.length;
  assert.equal(toggle(group).hidden,false);
  assert.deepEqual(display(group),before);
  toggle(group).click();
  assert.deepEqual(display(group),after);
  toggle(group).click();
  assert.deepEqual(display(group),before);
  assert.equal(posts.length,count);
}
(async()=>{
  const first=navigation("left");
  assert.equal(posts.length,0);
  delegate=p=>response(raw(p,shown('{"n":-9223372036854775808}'),shown('-9223372036854775808')));
  await start(first);
  switchView(first,['{"n":-9223372036854775808}','-9223372036854775808'],
    ['{\n  "n": -9223372036854775808\n}','-9223372036854775808']);
  assert.deepEqual(posts[0],{formula:editor,inputs:sample,execute:true,nested_step_detail:{call_id:"left",section:def,id:"result",
    expected_bundle:require("node:crypto").createHash("sha256").update(editor).digest("hex"),expected_plan:"a".repeat(64)}});
  const second=navigation("right");
  assert.deepEqual(display(first),["",""]);
  delegate=p=>response(raw(p,shown('{"n":9223372036854775807}'),shown('9223372036854775807')));
  await start(second);
  assert.deepEqual(display(second),['{"n":9223372036854775807}','9223372036854775807']);
  assert.equal(posts[1].nested_step_detail.call_id,"right");
  queuedAwayAndReturn();
  assert.deepEqual(display(second),["",""]);
  await start(second);
  assert.equal(posts.length,2); // Detached controls never silently re-arm.
  for (const [role,section] of [["main",""],["call",def],["",""]]) assert.equal(navigation("right",role,section),null);
  for (const modify of [
    s=>s.replace('"right"','"left"'),s=>s.replace('"result","section"','"result","id":"result","section"'),
    s=>s.replace('"nested_step_detail"','"root_output":{"private":"hidden"},"nested_step_detail"'),
    s=>s.replace('"json":"777"','"json":"not JSON"'),s=>s.replace('"json":"777"','"json":"'+("7".repeat(4097))+'"'),
    s=>s.replace('"status":"shown","json":"777"','"status":"unknown"'),
    s=>s+' '.repeat(65536),
  ]) {
    const row=navigation("right");
    delegate=p=>response(modify(raw(p,shown('{"n":123}'),shown('777'))));
    await start(row);
    assert.equal(row.children[3].hidden,true);
    assert.deepEqual(display(row),["",""]);
  }
  const row=navigation("left"); let resolve,started;
  const pending=new Promise(r=>started=r);
  delegate=(p,options)=>new Promise(r=>{resolve=()=>r(response(raw(p,shown("{}"),shown("42"))));started(options.signal);});
  const run=start(row),signal=await pending;
  queuedAwayAndReturn();
  assert.equal(execute("visualCallTrail.length"),0);
  resolve(); await run;
  assert.equal(signal.aborted,true); assert.deepEqual(display(row),["",""]);
  const edited=navigation("right"); let release, ready;
  const got=new Promise(r=>ready=r);
  delegate=p=>new Promise(r=>{release=()=>r(response(raw(p,shown("{}"),shown("42")))); ready();});
  const running=start(edited); await got;
  execute("inputs.value='{}'; revision++; clearNestedDetail()");
  release(); await running;
  assert.deepEqual(display(edited),["",""]);
  assert.equal(posts.length,11);
  execute("inputs.value="+JSON.stringify(sample));
  const branchRows=[{role:"main",operation:def},{role:"source_b",operation:def}];
  context.branchRows=branchRows;
  context.def=def;
  assert(execute('eligibleParallelDetail(branchRows,"main",def)'));
  assert(execute('eligibleParallelDetail(branchRows,"source_b",def)'));
  for (const [rows,role,operation] of [
    [branchRows,"source_b","local.other@1.0.0"],[branchRows,"call",def],[branchRows,"missing",def],
    [[...branchRows,branchRows[1]],"main",def],[[...branchRows,null],"main",def],
    [[branchRows[1],{role:"other",operation:def}],"source_b",def],
    [[...branchRows,...Array.from({length:7},(_,i)=>({role:"case"+i,operation:def}))],"main",def],
    [[...branchRows,{...branchRows[0],unexpected:true}],"main",def],
    [[...branchRows,{role:"bad\n",operation:def}],"main",def],
  ]) {
    Object.assign(context,{probeRows:rows,probeRole:role,probeTarget:operation});
    assert.equal(execute('eligibleParallelDetail(probeRows,probeRole,probeTarget)'),false);
  }
  for (const [role,value] of [["main","9"],["source_b","12"]]) {
    const eligible=execute('eligibleParallelDetail(branchRows,'+JSON.stringify(role)+',def)');
    const branch=navigation("split",role,"","parallel",eligible);
    assert(branch);
    assert(branch.children[0].textContent.includes("ветви «"+role+"» в PARALLEL «split»"));
    delegate=p=>response(raw(p,shown('{"n":'+value+'}'),shown(value)));
    await start(branch);
    switchView(branch,['{"n":'+value+'}',value],['{\n  "n": '+value+'\n}',value]);
    assert.deepEqual({...posts.at(-1).nested_step_detail,expected_bundle:"test"},
      {call_id:"split",section:def,id:"result",expected_bundle:"test",expected_plan:"a".repeat(64),role});
  }
  for (const change of [s=>s.replace('"role":"source_b"','"role":"main"'),s=>s.replace(',"role":"source_b"','')]) {
    const branch=navigation("split","source_b","","parallel",true);
    delegate=p=>response(change(raw(p,shown('{"n":123}'),shown("42"))));
    await start(branch);
    assert.deepEqual(display(branch),["",""]);
    assert.equal(branch.children[3].hidden,true);
  }
  const direct=navigation("right");
  delegate=p=>response(raw({...p,nested_step_detail:{...p.nested_step_detail,role:"main"}},shown("{}"),shown("42")));
  await start(direct);
  assert.deepEqual(display(direct),["",""]);
  for(const [role,section,control,eligible] of [
    ["main","","if",true],["main","","iterate",true],["main",def,"parallel",true],
    ["main","","parallel",false],["call","","parallel",true],["main\n","","parallel",true],
    ["main","",undefined,true],
  ]) assert.equal(navigation("split",role,section,control,eligible),null);
  assert.equal(posts.length,16);
  console.log("nested detail ordinary and PARALLEL exact-role requests, isolation, stale route and sample: PASS");
})().catch(e=>{console.error(e); process.exitCode=1;});
