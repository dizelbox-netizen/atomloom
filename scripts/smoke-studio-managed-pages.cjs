"use strict";
const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm");
const js=fs.readFileSync(require("node:path").join(__dirname,"../studio/assets/studio.js"),"utf8");
function cut(first,last) {const a=js.indexOf(first),b=js.indexOf(last,a+first.length);assert(a>=0&&b>a);return js.slice(a,b);}
const meta={kind:"Таблицы · текст",label:"Формула",description:"пример",format:"loom"};
const row=id=>({id,...meta});
const nodes=new Map();
function el(k) {
  if (k==="inputs") return inputs;
  if (!nodes.has(k)) nodes.set(k,{options:[],value:"",append(e){this.options.push(e);},addEventListener(event,fn){this[event]=fn;}});
  return nodes.get(k);
}
const fixtures=Array.from({length:540},(_,i)=>row("s-"+String(i).padStart(4,"0")));
const requested=[], exposed=[];
const search={value:""};
let malformed=false, slow, held;
const formula={value:"draft"}, inputs={value:"draft inputs",removeAttribute(){}}, status={};
const opts={
  AbortController,TextEncoder,TextDecoder,Blob,console,el,search,formula,inputs,status,revision:0,exampleChoiceTicket:0,
  location:{hash:""},addOption(menu,value,label){menu.options.push({value,label});},
  form:{querySelector(){return {};}},
  document:{querySelector(){return {};},getElementById:id=>id==="embedded-example-data"?{textContent:"{}"}:el(id)},
  window:{setTimeout,clearTimeout,confirm:()=>true},
  cancelAuthoring(){},cancelCurrent(){},resetSampleBuilder(){},discardVisualUndo(){},clearReceiptInspection(){},
  setKirovMode(){},refreshKirovFormat(){},refreshExampleHelp(){},refresh(){},found(r){exposed.push(r);},
  async fetch(_url,{body}) {
    const req=JSON.parse(body);
    requested.push(req);
    const reply=data=>new Response(JSON.stringify(data));
    if (req.action==="gallery_item_v1") {
      if (slow) await new Promise(resolve=>{held=resolve;});
      const id=malformed?"wrong-id":req.id;
      return reply({id,meta:{...meta,help:"Full, exact help"},formula:"loom 1;\nformula test;",inputs:'{"exact":9223372036854775807}'});
    }
    assert.equal(req.action,"gallery_list_v1");
    if(malformed) return reply({items:[row("a")],next_cursor:{q:"other",kind:"",id:"a"}});
    if(slow) await new Promise(resolve=>{held=resolve;});
    const hits=fixtures.filter(r=>r.id.includes(req.q) && r.id>(req.cursor?.id??""));
    const items=hits.slice(0,16);
    return reply({items,next_cursor:hits.length>16?{q:req.q,kind:"",id:items.at(-1).id}:null});
  },
};
const ctx=vm.createContext(opts);
const start=js.indexOf("function setupManagedGalleryPaging(");
vm.runInContext(cut("const SAMPLE_FORMULA =","const el =")+
  cut("async function chooseExample(","function refreshExampleHelp()")+js.slice(start)+
  '\nconst pager=setupManagedGalleryPaging({search,refresh,found,reserved:id=>id==="s-0000"});',ctx);
async function tick(){await new Promise(resolve=>setImmediate(resolve));}
async function run(){
  assert.equal(requested.length,0);
  vm.runInContext("pager.setActive(true)",ctx);
  await tick();
  assert.equal(requested.length,1);
  assert.equal(vm.runInContext("pager.rows.length",ctx),15);
  for(let i=1;i<34;i++) await el("studio-managed-gallery-next").click();
  assert.equal(requested.length,34);
  assert.equal(vm.runInContext("pager.done",ctx),true);
  assert.equal(vm.runInContext("pager.rows.length",ctx),539);
  assert.equal(new Set(exposed.map(r=>r.id)).size,539);
  assert(!requested.some(r=>r.action==="gallery_item_v1"));
  search.value="0539";
  slow=true;
  vm.runInContext("pager.query(false)",ctx);
  search.value="0538";
  const stale=held;
  slow=false;
  vm.runInContext("pager.query(false)",ctx);
  stale();
  await tick();
  assert.equal(vm.runInContext("pager.rows.map(r=>r.id).join()",ctx),"s-0538");
  search.value="new";
  malformed=true;
  vm.runInContext("pager.query(false)",ctx);
  await tick();
  assert.match(el("studio-managed-gallery-status").textContent,/Не удалось/);
  assert.equal(vm.runInContext("pager.rows.length",ctx),0);
  vm.runInContext("pager.setActive(false)",ctx);
  ctx.location.hash="#deep-linked";
  const calls=requested.length;
  let result=vm.runInContext('chooseExample("deep-linked",false)',ctx);
  assert.equal(await result,false);
  assert.equal(formula.value,"draft");
  malformed=false;
  slow=true;
  result=vm.runInContext('chooseExample("deep-linked",false)',ctx);
  ctx.location.hash="#editor";
  held();
  assert.equal(await result,false);
  assert.equal(formula.value,"draft");
  slow=false;
  ctx.location.hash="#deep-linked";
  result=vm.runInContext('chooseExample("deep-linked",false)',ctx);
  assert.equal(await result,true);
  assert.equal(requested.length,calls+3);
  assert.equal(formula.value,"loom 1;\nformula test;");
  assert.equal(inputs.value,'{"exact":9223372036854775807}');
  assert.equal(vm.runInContext('BUILTIN_EXAMPLES.get("deep-linked").help',ctx),"Full, exact help");
  assert.deepEqual(requested.slice(-3),Array(3).fill({action:"gallery_item_v1",id:"deep-linked"}));
  console.log("Managed Gallery 540 metadata rows / 34 requests, stale/invalid replies, exact one-item hydration and no preview requests.");
}
run().catch(error=>{console.error(error);process.exitCode=1;});
