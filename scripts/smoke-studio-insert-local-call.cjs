const {readFileSync}=require("node:fs"),vm=require("node:vm"),assert=require("node:assert/strict");
const s=readFileSync(process.argv[2],"utf8");
function part(a,b){const x=s.indexOf(a),y=s.indexOf(b,x);assert(x>=0&&y>x);return s.slice(x,y);}
class N {
  constructor(){this.children=[];this.value="";this.handlers={};this.open=true;this.isConnected=true;}
  append(...a){this.children.push(...a);}
  replaceChildren(){this.children=[];}
  addEventListener(k,f){this.handlers[k]=f;}
  fire(k){this.handlers[k]?.({preventDefault(){}});}
}
const section="local.caller@1.0.0", key="local.worker@2.0.0", pane={value:section}, tools={open:true}, calls=[];
let release;
const env=vm.createContext({document:{createElement:()=>new N()},kirovMode:false,location:{hash:"#compose"},formula:{value:"source"},
  visualTransformEpoch:2,revision:3,el:k=>k==="compose-tools"?tools:pane,
  addOption:(tag,value,text)=>tag.append({value,text}),visualRequest:(...a)=>{calls.push(a);return new Promise(r=>release=r);}});
vm.runInContext(s.match(/^const STARTER_ID = .*;$/m)[0]+part("function galleryFields(","function galleryText(")+part("function definitionImportKey(","function reviewedDefinitionSections(")+
  part("function isPortMap(","async function authoring(")+part("function hubReviewKey","const HUB_DIFF_FLAGS")+
  part("function exactVisualPin","function visualDuplicateStep"),env);
const d={section,sections:["",section,key],hash:"a".repeat(64),insert_bundle_sha256:"b".repeat(64),
  insert_carriers:[{ref:"inputs.x",kind:"int64"},{ref:"inputs.y",kind:"int64"},{ref:"inputs.marker",kind:"string"}],
  graph:{steps:[{id:"prior",output:"int64"}]}, insert_local_calls:{entry_plan_sha256:"c".repeat(64),
    targets:[{key,inputs:{n:"int64"},plan_sha256:"d".repeat(64)}]}};
env.visualData=d;
const make=(o=d)=>env.visualNamedAtomInsertion(o,"source",true);
const p=make();assert.equal(p.children[0].textContent,"Добавить вызов подформулы");
const f=p.children[1],[picker,id,ports,button]=[f.children[0].children[1],f.children[1].children[1],...f.children.slice(2)];
assert.deepEqual(picker.children.map(x=>x.value),["",key]);
picker.value=key;picker.fire("change");
const binding=ports.children[0].children[1];
assert.deepEqual(binding.children.map(x=>x.value),["","inputs.x","inputs.y"]);
id.value="chosen";id.fire("input");f.fire("submit");assert.equal(calls.length,0);
binding.value="inputs.marker";binding.fire("change");f.fire("submit");assert.equal(calls.length,0);
binding.value="inputs.y";binding.fire("change");
pane.value="";f.fire("submit");assert.equal(calls.length,0);pane.value=section;
f.fire("submit");f.fire("submit");assert.equal(calls.length,1);
const [action,body,empty,nav,current]=calls[0];
assert.equal(action,"visual_insert_local_call");assert.equal(empty,"");assert.equal(nav,null);
assert.deepEqual(JSON.parse(JSON.stringify(body)),{section,id:"chosen",operation:key,bindings:{n:"inputs.y"},
  expected_bundle:"b".repeat(64),expected_plan:"a".repeat(64),expected_entry_plan:"c".repeat(64),expected_target_plan:"d".repeat(64)});
assert(current());
p.open=false;p.fire("toggle");p.open=true;p.fire("toggle");assert(!current());release();
const fresh=make();assert(fresh);
for(const value of [null,{...d.insert_local_calls,entry_plan_sha256:"z"},{...d.insert_local_calls,
  targets:d.insert_local_calls.targets.map(v=>({...v,key:section}))},{...d.insert_local_calls,
  targets:d.insert_local_calls.targets.map(v=>({...v,plan_sha256:"bad"}))}]) {
  assert.equal(make({...d,insert_local_calls:value}),null);
}
assert(s.includes('action === "visual_insert_named_atom" || action === "visual_insert_local_call"'));
assert(s.includes('const localAddition = visualNamedAtomInsertion(data,describedSource,true);'));
console.log("PASS local call insertion picker: exact four pins, deliberate typed links only, stale/closed/malformed refused, no action on selection");
