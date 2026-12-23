"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const source = fs.readFileSync(process.argv[2], "utf8");
const lo = source.indexOf("function inspectedProjectionRows(");
const hi = source.indexOf("function appendPortableInspectorLinks(", lo);
assert.ok(lo >= 0 && hi > lo);
const ctx = vm.createContext({
  galleryFields: (obj, fields) => !!obj && Object.keys(obj).sort().join(",") === fields,
  isReceiptPin: value => typeof value === "string" && /^[0-9a-f]{64}$/.test(value),
});
vm.runInContext(source.slice(lo, hi), ctx);
const graph = {steps: ["x", "y"].map(id => ({id, output:"int64", operation:"object.get_int64@1.0.0"})),
  port_bindings: {x:[{port:"object",ref:"steps.a"}],y:[{port:"object",ref:"steps.b"}]}};
const children = [{step:"a",role:"call",operation:"local.a@1.0.0"},{step:"b",role:"call",operation:"local.b@1.0.0"}];
const x = {step:"x",call:"a",operation:"local.a@1.0.0",output:"second",kind:"int64",plan_sha256:"a".repeat(64)};
const y = {...x,step:"y",call:"b",operation:"local.b@1.0.0",plan_sha256:"b".repeat(64)};
assert.equal(ctx.inspectedProjectionRows([x,y],graph,children).length,2);
for (const rows of [undefined,[x,x],[{...x,call:"b"}],[{...x,kind:"bool"}],[{...x,secret:"no"}]]) {
  assert.equal(ctx.inspectedProjectionRows(rows,graph,children).length,0);
}
assert.match(source,/projection && \(reply\.section_plan_sha256 !== projection\.plan_sha256/);
assert.match(source,/if \(!valid\(\)\) return;/);
assert.match(source,/outputAnchors\.get\(portableFrame\?\.focusOutput\)/);
const {webcrypto}=require("node:crypto");
const clickStart=source.indexOf("function appendPortableInspectorLinks(");
const clickEnd=source.indexOf("function showPortableInspectorLocation(",clickStart);
assert.ok(clickStart>=0 && clickEnd>clickStart);
async function check(mode){
  const edge={step:"call2",role:"call",operation:"local.b@1.0.0"};
  const plan="b".repeat(64), entry="a".repeat(64);
  const frame={children:[edge],projections:[{step:"proj",call:"call2",operation:edge.operation,
    output:"second",kind:"int64",plan_sha256:plan}],entry,path:[],captured:{source:"exact source"}};
  const calls=[], rendered=[], elements=[];
  let settle,requested;
  const held=new Promise(r=>settle=r), fetched=new Promise(r=>requested=r);
  const target="http://127.0.0.1:7071/api/authoring";
  const stub=()=>({isConnected:true,textContent:"",setAttribute(){}});
  const env=vm.createContext({AbortController,TextEncoder,crypto:webcrypto,URL,location:{href:target},
    portableInspectorFetch:null,portableInspectorTicket:0,active:true,
    currentPortableInspector:f=>env.active&&f===frame,
    document:{createElement:stub},
    visualButton:(label,click)=>({...stub(),label,click}),
    fetch:async (url,request)=>{
      calls.push([url,JSON.parse(request.body)]);requested();return held;
    },
    readGalleryReply:async r=>r.data,
    galleryFields:(o,c)=>Object.keys(o).sort().join(",")===c,
    isReceiptPin:v=>/^[0-9a-f]{64}$/.test(v),
    portableInspectorGraph:()=>true,
    showFormulaInspector:(...args)=>rendered.push(args),
  });
  vm.runInContext(source.slice(clickStart,clickEnd),env);
  env.appendPortableInspectorLinks({append:x=>elements.push(x)},{id:"proj"},frame);
  assert.equal(elements.length,1);
  assert.match(elements[0].label,/second/);
  const click=elements[0].click();
  await fetched;
  const [path,body]=calls[0];
  assert.equal(path,"/api/authoring");
  assert.deepEqual(body.path,[edge]);
  assert.equal(body.action,"inspect_portable_bundle_section");
  assert.equal(body.formula,"exact source");
  assert.equal("inputs" in body,false);
  assert.equal("execute" in body,false);
  if(mode==="stale"){env.active=false;env.portableInspectorTicket++;elements[0].isConnected=false;}
  settle({url:target,redirected:false,data:{children:[],depth_limit_reached:false,
    entry_plan_sha256:entry,source_sha256:body.expected_source,section:edge.operation,
    section_plan_sha256:mode==="wrong-pin"?"c".repeat(64):plan,
    graph:{outputs:mode==="wrong-output"?{first:"int64"}:{first:"int64",second:"int64"}},
  }});
  await click;
  assert.equal(rendered.length,mode==="valid"?1:0);
  if(mode==="valid") assert.equal(rendered[0][3].portableFrame.focusOutput,"second");
  assert.equal(calls.length,1);
}
(async()=>{for(const c of ["valid","stale","wrong-pin","wrong-output"])await check(c);
 console.log("Projection click: exact second output focus; stale and wrong child denied; no Preview request.");
})().catch(err=>{console.error(err);process.exitCode=1;});

