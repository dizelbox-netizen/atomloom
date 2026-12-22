const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm");
const s=fs.readFileSync(process.argv[2],"utf8");
class N{
 constructor(kind){this.kind=kind;this.children=[];this.value="";this.handlers={};this.isConnected=true;}
 append(...a){this.children.push(...a);}
 replaceChildren(){this.children=[];}
 addEventListener(k,f){this.handlers[k]=f;}
 fire(k){this.handlers[k]?.({preventDefault(){}});}
}
const section="local.demo@1.0.0", hits=[], pane={value:section};
let release;
const env=vm.createContext({document:{createElement:k=>new N(k)},kirovMode:false,location:{hash:"#compose"},formula:{value:"source"},
 visualTransformEpoch:2,revision:3,el:()=>pane,addOption:(x,value,text)=>x.append({value,text}),
 galleryFields:(x,k)=>Object.keys(x).sort().join(",")===k,
 visualRequest:(...a)=>{hits.push(a);return new Promise(r=>release=r);}});
vm.runInContext(s.slice(s.indexOf("const STARTER_ID"),s.indexOf("const STARTER_ID")+s.slice(s.indexOf("const STARTER_ID")).indexOf("\n")+1)+s.slice(s.indexOf("function hubReviewKey"),s.indexOf("const HUB_DIFF_FLAGS"))+s.slice(s.indexOf("function exactVisualPin"),s.indexOf("function visualDuplicateStep")),env);
const d={section,sections:[section],hash:"a".repeat(64),insert_bundle_sha256:"b".repeat(64),
 insert_carriers:[{ref:"inputs.first",kind:"string"},{ref:"inputs.second",kind:"string"},{ref:"steps.prior",kind:"int64"}],
 graph:{steps:[{id:"prior",output:"int64",optional_backend_field:true}]},atoms:[{substitute:true,key:"fixture.pair@1.0.0",output:"object",inputs:{label:"string",number:"int64"}},
 {substitute:false,key:"local.not_atom@1.0.0",output:"int64",inputs:{}}]};
env.visualData=d;
const p=env.visualNamedAtomInsertion(d,"source"), form=p.children[1];
const [atom,id,ports,submit]=[form.children[0].children[1],form.children[1].children[1],...form.children.slice(2)];
assert.deepEqual(atom.children.map(x=>x.value),["","fixture.pair@1.0.0"]);
atom.value="fixture.pair@1.0.0";atom.fire("change");
const [label,num]=ports.children.map(x=>x.children[1]);
assert.deepEqual(label.children.map(x=>x.value),["","inputs.first","inputs.second"]);
assert.deepEqual(num.children.map(x=>x.value),["","steps.prior"]);
id.value="new_atom";id.fire("input");form.fire("submit");assert.equal(hits.length,0);
label.value="inputs.second";label.fire("change");
num.value="inputs.first";num.fire("change");form.fire("submit");assert.equal(hits.length,0);
num.value="steps.prior";num.fire("change");
id.value="prior";id.fire("input");form.fire("submit");assert.equal(hits.length,0);
id.value="new_atom";id.fire("input");pane.value="sibling";form.fire("submit");assert.equal(hits.length,0);
pane.value=section;form.fire("submit");form.fire("submit");assert.equal(hits.length,1);
const [action,body,raw,nav,current]=hits[0];
assert.equal(action,"visual_insert_named_atom");assert.equal(raw,"");assert.equal(nav,null);
assert.deepEqual(JSON.parse(JSON.stringify(body)),{section,expected_bundle:d.insert_bundle_sha256,expected_plan:d.hash,id:"new_atom",operation:"fixture.pair@1.0.0",
 bindings:{label:"inputs.second",number:"steps.prior"}});
assert(current());env.revision++;assert(!current());release();
for(const bad of [null,[d.insert_carriers[0],d.insert_carriers[0]],[{ref:"$inputs.first",kind:"string"}],[{ref:"other.x",kind:"int64"}]])
 assert.equal(env.visualNamedAtomInsertion({...d,insert_carriers:bad},"source"),null);
for(const malformed of [
 {...d,atoms:null},{...d,atoms:[null,...d.atoms]},{...d,atoms:[...d.atoms,d.atoms[0]]},
 {...d,atoms:[{...d.atoms[0],inputs:null}]},{...d,atoms:[{...d.atoms[0],substitute:"yes"}]},
 {...d,atoms:[{...d.atoms[0],inputs:{label:"bogus"}}]},
 ...["fixture.pair@1.0.0\n","fixture .pair@1.0.0","fixture.pair@01.0.0","fixture.pair@1.0.0-rc"].map(key=>({...d,atoms:[{...d.atoms[0],key}]})),
 {...d,atoms:Array(2049).fill(d.atoms[0])},{...d,graph:{steps:null}},{...d,graph:{steps:[null]}},
 {...d,graph:{steps:[d.graph.steps[0],d.graph.steps[0]]}},
 {...d,graph:{steps:[{id:"prior",output:"bogus"}]}},
 {...d,graph:{steps:Array(129).fill(d.graph.steps[0])}},
]) assert.equal(env.visualNamedAtomInsertion(malformed,"source"),null);
assert(env.visualNamedAtomInsertion({...d,atoms:[{...d.atoms[0],description:"optional native field"},d.atoms[1]]},"source"));
assert(s.includes("if (visualData?.section) return;"));
assert(s.includes("navigation.expectedHash && data.hash !== navigation.expectedHash"));
console.log("Named atom form: compiler carriers only, no defaults, exact selected references and source/section/revision guards.");
