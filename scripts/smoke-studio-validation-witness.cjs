"use strict";
const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm"),{webcrypto,createHash}=require("node:crypto");
const s=fs.readFileSync(process.argv[2],"utf8");
const i=s.indexOf("function reducedValidationWitnessReceipt"), j=s.indexOf('labBehaviorForm.addEventListener("submit"',i);
const tail=s.indexOf("\n});",j)+4;
class Node{
 constructor(){this.nodes=[];this.handlers={};this.attrs=new Map();this.hidden=true;this.open=true;this.textContent="";this.value="";this.files=[];}
 append(node){this.nodes.push(node);}
 replaceChildren(){this.nodes=[];}
 addEventListener(k,v){this.handlers[k]=v;}
 setAttribute(k,v){this.attrs.set(k,v);}
 removeAttribute(k){this.attrs.delete(k);}
 flatten(){return this.textContent+this.nodes.map(n=>n.flatten()).join("\n");}
}
const nodes=new Map(), el=k=>{if(!nodes.has(k))nodes.set(k,new Node());return nodes.get(k);};
const pin=(c)=>c.repeat(64);
const val={schema:1,status:"one_row_minimal",contract_sha256:pin("a"),case_sha256:pin("b"),plan_sha256:[pin("c"),pin("d")],input_rows:4,pairs:6,retained_ordinals:[0,3]};
const wire=x=>JSON.stringify(x)+"\n";
const env=vm.createContext({el,document:{createElement:()=>new Node()},location:{hash:"#compose"},URL,
 window:new Node(),isReceiptPin:x=>typeof x==="string"&&/^[a-f0-9]{64}$/.test(x),
 exactReplayUTF8:async file=>file.reply,
 crypto:webcrypto,TextEncoder,fetch:()=>{throw Error("HTTP forbidden");}});
vm.runInContext(s.slice(i,tail),env);
const parse=vm.runInContext("reducedValidationWitnessReceipt",env);
assert.equal(JSON.stringify(parse(wire(val))),JSON.stringify({input_rows:4,pairs:6,retained_ordinals:[0,3]}));
assert.equal(parse(wire({...val,input_rows:0,pairs:1,retained_ordinals:[]})).pairs,1);
assert.equal(parse(wire({...val,input_rows:64,pairs:128,retained_ordinals:[63]})).retained_ordinals[0],63);
for(const text of [wire(val).trim(),wire(val)+"\n",wire(val).replace('{"schema":1','{"schema":1,"schema":1'),
 wire(val).replace('"schema":1,"status":"one_row_minimal"','"status":"one_row_minimal","schema":1'),
 ...[{extra:"CANARY"},{pairs:0},{pairs:4},{pairs:11},{pairs:6.5},{input_rows:65},{input_rows:0,pairs:2,retained_ordinals:[]},
   {plan_sha256:[pin("c"),pin("c")]},{retained_ordinals:[0,0]},{retained_ordinals:[3,0]},{retained_ordinals:[4]},{retained_ordinals:[-1]}]
  .map(change=>wire({...val,...change}))]) assert.throws(()=>parse(text));
const file=el("lab-behavior-file"), field=el("lab-behavior-pin"), frozen=el("lab-behavior-frozen-pin"),
 form=el("lab-behavior-form"), result=el("lab-behavior-result");
const raw=wire(val), sha=createHash("sha256").update(raw).digest("hex");
const submit=()=>form.handlers.submit({preventDefault(){}});
(async()=>{
 file.files=[{reply:raw}];await submit();assert(result.hidden);
 field.value=pin("a");await submit();assert(result.hidden);
 field.value=sha;frozen.value=pin("c");await submit();assert(result.hidden);
 frozen.value="";await submit();assert(!result.hidden);
 const output=result.flatten();
 assert(output.includes("Строк на входе: 4")&&output.includes("Пар сравнительных запусков: 6")&&output.includes("нумерация с 1): 1, 4"));
 for(const c of "abcd")assert(!output.includes(pin(c)));
 assert(!output.includes(sha)&&!output.includes("CANARY"));
 let resolve;
 file.files=[{reply:new Promise(r=>{resolve=r;})}];
 const old=submit();
 env.location.hash="#editor";env.window.handlers.hashchange({newURL:"http://127.0.0.1:7071/#editor"});
 env.location.hash="#compose";env.window.handlers.hashchange({newURL:"http://127.0.0.1:7071/#compose"});
 resolve(raw);await old;assert(result.hidden);assert.equal(result.nodes.length,0);
 assert(!s.slice(i,tail).includes("fetch("));
 console.log("Passive witness receipt: strict canonical bytes, mandatory file pin, bounded exact statistics only, stale route/forbidden frozen pin, no HTTP.");
})().catch(e=>{console.error(e);process.exitCode=1;});
