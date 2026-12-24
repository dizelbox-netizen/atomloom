"use strict";
const assert=require("node:assert/strict"), fs=require("node:fs"), path=require("node:path"),vm=require("node:vm");
const all=fs.readFileSync(path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const start=all.indexOf("// Visual typed goal builder:"),end=all.indexOf("// End visual typed goal builder.");
assert(start>=0&&end>start);
const code=all.slice(start,end),nodes=new Map(),hooks={},observers=[];
const make=()=>({value:"",open:true,hidden:false,disabled:false,textContent:"",children:[],listeners:{},
 addEventListener(k,v){(this.listeners[k]??=[]).push(v)},replaceChildren(...x){this.children=x},append(...x){this.children.push(...x)}});
const el=id=>{if(!nodes.has(id))nodes.set(id,make());return nodes.get(id)};
const f=name=>el("lab-goal-builder-"+name);
function click(node,type="click"){for(const cb of node.listeners[type]??[])cb();}
const tick=()=>new Promise(resolve=>setImmediate(resolve));
const atom=(name="integer.add",output="int64",inputs={left:"int64",right:"int64"})=>({name,version:"1.0.0",effect:"pure",inputs,output});
const exact=atom(), key=exact.name+"@"+exact.version;
const source=el("formula"),inputs=el("inputs"),goal=el("goal"),pin=el("pin"),profile=el("profile");
source.value="untouched formula";inputs.value='{"x":9223372036854775807}';profile.value="chain";
const calls=[], location={hash:"#compose",href:"http://127.0.0.1:7071/#compose"};
let allowed=true, clears=0, reply, confirmCount=0;
const context=vm.createContext({el,formula:source,inputs,importer:el("importer"),revision:1,location,Blob,AbortController,URL,
 STARTER_KINDS:["string","int64","bool","object","array","records","money","null"],STARTER_ID:/^[A-Za-z][A-Za-z0-9_-]{0,63}$/,
 literalChainProfile:profile,literalChainGoal:goal,literalChainPin:pin,literalChainPanel:el("lab"),literalChainTools:el("tools"),
 literalChainOpen:()=>el("lab").open&&el("tools").open&&location.hash==="#compose",
 literalChainOperation:s=>/^[A-Za-z][A-Za-z0-9_.-]*@[0-9]+\.[0-9]+\.[0-9]+$/.test(s),
 literalChainGoalAllowed:raw=>typeof raw==="string"&&raw.isWellFormed()&&new Blob([raw]).size<=16384,
 clearLabLiteralChain(){clears++},addOption(node,value,label){node.children.push({value,textContent:label})},
 document:{createElement:make},MutationObserver:class{constructor(cb){observers.push(cb)} observe(){}},
 window:{addEventListener(k,cb){hooks[k]=cb},setTimeout,clearTimeout,confirm(){confirmCount++;return allowed}},
 fetch:async(url,opt)=>{const body=JSON.parse(opt.body);calls.push(body);assert.equal(url,"/api/authoring");assert.equal(opt.redirect,"error");return reply(body);},
 readGalleryReply:async r=>r.data});
function ok(data){return {ok:true,redirected:false,url:"http://127.0.0.1:7071/api/authoring",data}}
function page(atoms=[exact],next){return ok({page:{atoms,total:atoms.length,...(next?{next}:{})}})}
function standard(body){return body.action==="atom_search"?page():ok({atom:exact,summary:"sample"})}
reply=standard;
f("depth").value="2";f("states").value="64";f("candidates").value="8";
vm.runInContext(code,context);
const type=(name,value)=>{f(name).value=value;click(f(name),"input");};
const add=(kind,value)=>{type("literal-kind",kind);type("literal-value",value);click(f("add-literal"))};
const find=async()=>{click(f("search"));await tick();await tick();};
const choose=async(i=0)=>{const node=f("results").children[i];assert(node);click(node.children[1]);await tick();await tick();};
const count=name=>f(name).children.length;
const clear=()=>click(f("clear"));
const defer=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {promise,resolve}};
(async()=>{
 await find();assert.equal(count("results"),1);assert.equal(count("atoms"),0);assert.equal(calls.length,1);
 await choose();assert.equal(count("atoms"),1);assert.deepEqual(calls[1],{action:"atom_detail",operation:key});
 await choose();assert.equal(calls.length,2);
 add("int64","-9223372036854775808");add("int64","9223372036854775807");add("string","😀");add("bool","false");
 assert.equal(count("literals"),4);
 for(const invalid of ["9223372036854775808","-9223372036854775809","-0","01","1e3","+1"," 1","1.0","9223372036854775807"])add("int64",invalid);
 add("bool","False");add("string","\ud800");
 assert.equal(count("literals"),4);
 goal.value="old exact goal";pin.value="old pin";allowed=false;click(f("build"));
 assert.equal(goal.value,"old exact goal");assert.equal(pin.value,"old pin");assert.equal(clears,0);
 allowed=true;click(f("build"));assert.equal(clears,1);assert.equal(pin.value,"");
 assert.match(goal.value,/"value": -9223372036854775808/);assert.match(goal.value,/"value": 9223372036854775807/);
 assert.match(goal.value,/"value": "😀"/);assert.match(goal.value,/"value": false/);
 const parsed=JSON.parse(goal.value);assert.deepEqual(parsed.allow,[key]);assert.equal(parsed.input,"int64");assert.equal(parsed.output,"int64");
 assert.equal(source.value,"untouched formula");assert.equal(inputs.value,'{"x":9223372036854775807}');assert.equal(confirmCount,2);
 for(let i=0;i<4;i++)add("string","literal"+i);
 add("string","ninth");assert.equal(count("literals"),8);
 // Invalid / changed exact descriptor never enters the allowlist.
 clear();reply=body=>body.action==="atom_search"?page([exact,atom("z.effect","int64",{a:"int64",b:"int64",c:"int64"})]):ok({atom:atom("integer.add","string")});
 await find();assert.equal(count("results"),1);await choose();assert.equal(count("atoms"),0);
 const bad={...exact,capabilities:["write"]};reply=()=>page([bad]);await find();assert.equal(count("results"),0);
 reply=()=>page([exact,exact]);await find();assert.equal(count("results"),0);
 reply=()=>page([exact],"wrong");await find();assert.equal(count("results"),0);
 reply=standard;
 // Stale request after input/revert, editor revision, close/reopen, and route changes.
 for(const event of ["query","editor","close","route","profile","goal"]){
   clear();const held=defer();reply=()=>held.promise;click(f("search"));await tick();
   if(event==="query"){type("query","different");type("query","");}
   if(event==="editor"){context.revision++;click(source,"input");}
   if(event==="close"){f("panel").open=false;observers[0]([{oldValue:""}]);f("panel").open=true;}
   if(event==="route"){location.hash="#catalog";hooks.hashchange();location.hash="#compose";}
   if(event==="profile"){profile.value="expression";click(profile,"change");profile.value="chain";click(profile,"change");}
   if(event==="goal"){goal.value+=" ";click(goal,"input");}
   held.resolve(page());await tick();await tick();assert.equal(count("results"),0,event);
 }
 clear();reply=standard;await find();const held=defer();reply=()=>held.promise;click(f("results").children[0].children[1]);await tick();
 context.revision++;click(source,"input");held.resolve(ok({atom:exact}));await tick();await tick();assert.equal(count("atoms"),0);
 // Native Go json.Marshal EscapeHTML total byte bound, while raw emitted text remains exact.
 clear();reply=standard;await find();await choose();allowed=true;
 add("string","<".repeat(256));add("string",">".repeat(256));click(f("build"));assert.match(goal.value,/<{256}/);
 const accepted=goal.value, priorClears=clears;
 add("string","&".repeat(256));click(f("build"));assert.equal(goal.value,accepted);assert.equal(clears,priorClears);
 clear();await find();await choose();
 add("string","<".repeat(256));add("string",">".repeat(256));
 // 3076 + 1016 + 4 = 4096 exactly: 169 escaped characters, 2 quotes, then two ASCII characters + quotes.
 add("string","&".repeat(169));add("string","xy");click(f("build"));assert.match(goal.value,/&{169}/);
 const atLimit=goal.value;add("string","z");click(f("build"));assert.equal(goal.value,atLimit);
 clear();await find();await choose();add("string","\u2028".repeat(85));add("string","\u2029".repeat(85));
 click(f("build"));assert(JSON.parse(goal.value).literals.every(x=>x.value.length===85));
 // Expression profile uses two distinct named inputs, raw scalar exact boundaries, and cap four.
 profile.value="expression";click(profile,"change");reply=standard;await find();await choose();
 type("name-a","record");type("name-b","baseline");type("kind-a","object");type("kind-b","string");
 for(let i=0;i<4;i++) add("string","field"+i);add("string","too many");assert.equal(count("literals"),4);
 type("name-b","record");const before=goal.value;click(f("build"));assert.equal(goal.value,before);
 type("name-b","baseline");click(f("build"));const exp=JSON.parse(goal.value);
 assert.deepEqual(exp.inputs,{record:"object",baseline:"string"});assert(!Object.hasOwn(exp,"max_depth"));assert.equal(exp.max_calls,2);
 // Twelve distinct version-pinned atoms, explicit selection only.
 clear();const many=Array.from({length:12},(_,i)=>atom("integer.test"+String(i).padStart(2,"0")));
 reply=body=>body.action==="atom_search"?page(many):ok({atom:many.find(a=>a.name+"@"+a.version===body.operation)});
 await find();assert.equal(count("results"),12);for(let i=0;i<12;i++)await choose(i);assert.equal(count("atoms"),12);
 reply=body=>body.action==="atom_search"?page([atom("integer.zz")]):ok({atom:atom("integer.zz")});
 await find();await choose();assert.equal(count("atoms"),12);
 profile.value="grid";click(profile,"change");assert(f("panel").hidden);const n=calls.length;click(f("search"));click(f("build"));assert.equal(calls.length,n);
 assert(calls.every(x=>["atom_search","atom_detail"].includes(x.action)));
 console.log("PASS visual goal builder exact Int64/UTF8, caps, metadata types/version, dirty decline, stale request/profile/route guards, no execution");
})().catch(e=>{console.error(e);process.exitCode=1});
