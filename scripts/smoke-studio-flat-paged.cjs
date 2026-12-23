const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm");
const s=fs.readFileSync(process.argv[2],"utf8");
class N {
 constructor(){this.children=[];this.value="";this.handlers={};this.isConnected=true;this.open=true;}
 append(...a){this.children.push(...a);}
 replaceChildren(){this.children=[];}
 setAttribute(){}
 addEventListener(k,f){(this.handlers[k]??=[]).push(f);}
 fire(k){for(const f of this.handlers[k]??[])f({preventDefault(){}});}
}
const part=(a,b)=>{const i=s.indexOf(a),j=s.indexOf(b,i);assert(i>=0&&j>i);return s.slice(i,j);};
const section="",key="test.zzlast@1.0.0",origin="http://127.0.0.1:7071";
const last={name:"test.zzlast",version:"1.0.0",effect:"pure",output:"int64",inputs:{value:"int64"}};
const miss={...last,name:"test.first",inputs:{missing:"records"}};
const tick=()=>new Promise(resolve=>setImmediate(resolve));
(async()=>{
 const helper=vm.createContext({URL,location:{href:origin+"/#compose"}});
 vm.runInContext(part("async function visualDescribeResponse(","function visualArgumentRewire("),helper);
 const deny={status:422,ok:false,json:async()=>({error:{code:"limit"}})};
 const bundle="# comment\nloom # next token\n1; formula flat;";
 const sent=[];
 const request=async body=>{sent.push(body);return sent.length===1 ? deny :
   {ok:true,url:origin+"/api/authoring",json:async()=>({compact_flat:true,section:"",hash:"a".repeat(64)})};};
 assert((await helper.visualDescribeResponse({action:"visual_describe",formula:bundle},request,()=>true,true)).response.ok);
 assert.equal(sent.length,2);assert(sent[1].compact_flat);assert.equal(sent[1].compact_named,undefined);
 let dispatch=0;
 assert.equal((await helper.visualDescribeResponse({formula:"loom 1;"},async()=>{dispatch++;return deny;},()=>true,false)).response.status,422);assert.equal(dispatch,1);
 let current=true, release;
 const delayed=await (async()=>{
   const task=helper.visualDescribeResponse({formula:bundle},async body=>{
     if(!body.compact_flat)return deny;
     return new Promise(r=>release=r);
   },()=>current,true);
   await tick();
   assert(release);current=false;
   release({ok:true,url:origin+"/api/authoring",json:async()=>({compact_flat:true,section:""})});
   return await task;
 })();
 assert.equal(delayed,null);
 for(const total of [2048,2049,5000]){
  const hits=[],writes=[],pane={value:section},tools={open:true};
  const env=vm.createContext({document:{createElement:()=>new N()},kirovMode:false,location:{hash:"#compose",href:origin+"/#compose"},
   formula:{value:"source"},visualTransformEpoch:2,visualTicket:7,revision:3,el:k=>k==="compose-tools"?tools:pane,
   addOption:(x,value,text)=>x.append({value,text}),AbortController,TextEncoder,URL,window:{setTimeout,clearTimeout},
   galleryFields:(x,k)=>Object.keys(x).sort().join(",")===k,
   fetch:(url,opts)=>new Promise(resolve=>hits.push({url,body:JSON.parse(opts.body),signal:opts.signal,resolve:data=>resolve({ok:true,url:origin+url,json:async()=>data})})),
   visualRequest:(...a)=>{writes.push(a);return new Promise(()=>{});}});
  vm.runInContext(s.match(/^const STARTER_ID = .*;$/m)[0]+part("function hubReviewKey","const HUB_DIFF_FLAGS")+part("function exactVisualPin","function visualDuplicateStep"),env);
  const d={section,sections:[],compact_flat:true,rename_steps:true,hash:"a".repeat(64),
   graph:{inputs:{n:"int64",text:"string"},steps:[{id:"prior",output:"int64"}]},atoms:[]};
  env.visualData=d;
  const panel=env.visualNamedAtomInsertion(d,"source"),form=panel.children[1],search=panel.children[2];
  const picker=form.children[0].children[1],id=form.children[1].children[1],ports=form.children[2],submit=form.children[3];
  const [query,,next]=search.children;
  assert.equal(hits.length,0);
  query.value="old";search.fire("submit");query.value="test";search.fire("submit");
  assert(hits[0].signal.aborted);
  hits[1].resolve({page:{atoms:[miss],total,next:"test.first@1.0.0"}});await tick();
  hits[0].resolve({page:{atoms:[last],total}});await tick();
  assert.deepEqual(picker.children.map(x=>x.value),[""]);assert(!next.disabled);
  next.fire("click");assert.equal(hits[2].body.query.after,"test.first@1.0.0");
  hits[2].resolve({page:{atoms:[last],total}});await tick();
  assert.deepEqual(picker.children.map(x=>x.value),["",key]);assert(next.disabled);
  id.value="new_atom";id.fire("input");picker.value=key;picker.fire("change");
  hits[3].resolve({atom:{...last,version:"2.0.0"}});await tick();
  assert(submit.disabled);assert.equal(ports.children.length,0);
  picker.fire("change");env.visualTransformEpoch++;hits[4].resolve({atom:last});await tick();
  assert(submit.disabled);assert.equal(ports.children.length,0);assert.equal(writes.length,0);
  // Fresh panel after navigation; explicitly choose and bind, never auto-submit.
  env.visualData=d;
  const p2=env.visualNamedAtomInsertion(d,"source"), f2=p2.children[1], s2=p2.children[2];
  const a2=f2.children[0].children[1], id2=f2.children[1].children[1], out=f2.children[2];
  s2.fire("submit");hits[5].resolve({page:{atoms:[last],total}});await tick();
  a2.value=key;a2.fire("change");hits[6].resolve({atom:last});await tick();
  const binding=out.children[0].children[1];assert.deepEqual(binding.children.map(x=>x.value),["","inputs.n","steps.prior"]);
  id2.value="new_atom";id2.fire("input");binding.value="inputs.text";f2.fire("submit");assert.equal(writes.length,0);
  binding.value="steps.prior";f2.fire("submit");f2.fire("submit");assert.equal(writes.length,1);
  const [verb,body,,,current]=writes[0];assert.equal(verb,"visual_edit");
  assert.deepEqual(JSON.parse(JSON.stringify(body)),{mode:"append",role:"step",name:"",statement:"let new_atom = test.zzlast@1.0.0(value = $steps.prior);"});
  assert(current());env.revision++;assert(!current());
  assert(hits.every(x=>["atom_search","atom_detail"].includes(x.body.action)));
 }
 console.log("PASS paged compact-flat picker 2048/2049/5000: late compatible page, stale search, wrong exact version, stale detail, explicit typed edit");
})().catch(e=>{console.error(e);process.exitCode=1;});
