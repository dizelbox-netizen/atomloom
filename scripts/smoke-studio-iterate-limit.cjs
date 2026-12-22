const assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm');
const src=fs.readFileSync(process.argv[2],'utf8');
const start=src.indexOf('function visualIterateLimitEditor('),end=src.indexOf('function visualTransformItemsEditor(');
assert(start>=0 && end>start);
const node=()=>({children:[],events:{},dataset:{},append(...x){this.children.push(...x);},addEventListener(k,v){this.events[k]=v;}});
const nav={value:'local.example@1.0.0'};
const calls=[];
const ctx={kirovMode:false,formula:{value:'formula-source'},location:{hash:'#compose'},
  document:{createElement:node},visualButton:(label,invoke)=>({label,invoke}),
  isReceiptPin:pin=>/^[0-9a-f]{64}$/.test(pin),el:()=>nav,visualRequest:(...args)=>calls.push(args)};
vm.runInNewContext(src.slice(start,end),ctx);
const data={section:nav.value,sections:['',nav.value],hash:'a'.repeat(64),iterate_source_sha256:'b'.repeat(64),
  graph:{control_targets:{loop:[{role:'main',operation:'local.round@1.0.0',iteration_limit:4}]}}};
ctx.visualData=data;
const editor=ctx.visualIterateLimitEditor(data,{name:'loop'},ctx.formula.value);
assert(editor && Object.hasOwn(editor.dataset,'iterateLimit'));
const [label,apply]=editor.children,input=label.children[1];
assert.equal(input.value,'4'); assert.equal(apply.disabled,true);
for (const value of ['-1','04','4','65','1e1',' 3','']) {
  input.value=value;input.events.input();apply.invoke();
  assert(apply.disabled && calls.length===0);
}
input.value='64'; input.events.input();
assert(!apply.disabled);
const fields={step:'loop',expected_source:data.iterate_source_sha256,expected_plan:data.hash,limit:64};
apply.invoke();
assert.equal(calls.length,1);
assert.equal(calls[0][0],'visual_set_iterate_limit');
assert.deepEqual(JSON.parse(JSON.stringify(calls[0][1])),fields);
assert(calls[0][4]());
nav.value=''; assert(!calls[0][4]()); apply.invoke(); assert.equal(calls.length,1);
nav.value=data.section; ctx.location.hash='#catalog'; apply.invoke(); assert.equal(calls.length,1);
ctx.location.hash='#compose'; ctx.formula.value='stale formula'; apply.invoke(); assert.equal(calls.length,1);
assert.equal(ctx.visualIterateLimitEditor({...data,iterate_source_sha256:''},{name:'loop'},ctx.formula.value),null);
assert(src.includes('!response.ok'));
assert(src.includes('rememberVisualEdit(source)'));
assert(src.includes('visualTransformEpoch !== transformEpoch'));
assert(src.includes('Лимит ITERATE изменён. Входной JSON не изменён; запуска не было.'));
console.log('Visual ITERATE control: exact numeric limits/request, wrong or stale selection refused, guarded source-only flow.');
