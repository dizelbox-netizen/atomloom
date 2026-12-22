"use strict";
const assert=require("node:assert/strict"), fs=require("node:fs"), vm=require("node:vm"), path=require("node:path");
const here=__dirname, js=fs.readFileSync(process.argv[2]??path.join(here,"candidate/studio/assets/studio.js"),"utf8");
const receipt=fs.readFileSync(process.argv[3]??path.join(here,"native-contract.json"),"utf8");
const [raw]=receipt.split('"input_schema":')[1].split(',"output_schema":');
const galleryFields=(v,keys)=>Object.keys(v).sort().join(",")===keys;
const start=js.indexOf("function lockedObjectFields(raw)"),end=js.indexOf("const lockedAPIDisclosure",start);
assert(start>=0&&end>start);
class Node{
  constructor(tag){this.tag=tag;this.hidden=true;this.nodes=[];this.textContent="";}
  append(...nodes){this.nodes.push(...nodes);}
  replaceChildren(){this.nodes=[];}
}
const nodes=new Map(), el=name=>{if(!nodes.has(name))nodes.set(name,new Node(name));return nodes.get(name);};
const renderer={el,document:{createElement:tag=>new Node(tag)},code:s=>s};
const env=vm.createContext({galleryFields,...renderer});
const clean=js.slice(js.indexOf("function clearLockedAPI()"),js.indexOf("for (const control of [lockedAPIManifest"));
const project=vm.runInContext(js.slice(start,end)+"; lockedObjectProjection",env);
const render=vm.runInContext("let lockedAPIRequest=null, lockedAPIButton={}, lockedAPIStatus={}; function clearLockedAPISample(reset) { if (reset !== true) throw new Error(); }"+clean+";renderLockedObjectFields",env);
const noSource=vm.runInNewContext(js.slice(start,end)+"; lockedObjectProjection",{galleryFields,JSON:{parse:(s,r)=>JSON.parse(s,(k,v)=>r(k,v))}});
const mix=raw.replace('"properties":{"request"', '"properties":{"batch":{"type":"string"},"request"').replace('"required":["request"]','"required":["batch","request"]');
const legacy=raw.replace(raw.slice(raw.indexOf('{"additionalProperties"', raw.indexOf('"request"')),raw.indexOf('},"required":["request"]')),'{"type":"object"}');
const valid=project(raw,true);
assert.equal(valid.name,"request");assert.equal(JSON.stringify(valid.fields),JSON.stringify([
 {name:"items",kind:"records",cap:"2",columns:[{name:"id",kind:"int64",nullable:false,minimum:"-9223372036854775808",maximum:"9223372036854775807"},{name:"tag",kind:"string",nullable:false}]},
 {name:"note",kind:"string",nullable:true},{name:"warehouse",kind:"string",nullable:false},
]));
assert.equal(project(mix,true).name,"request");
const nested=raw.slice(raw.indexOf('{"additionalProperties"', raw.indexOf('"request"')),raw.indexOf('},"required":["request"]'));
for(const bad of [
 legacy,raw.replace('"request":','"other":'+nested+',"request":').replace('"required":["request"]','"required":["other","request"]'),
 raw.replace('"request":','"request":'+nested+',"request":'),
 raw.replace('"maxItems":2','"maxItems":257'),raw.replace('-9223372036854775808','-9223372036854775807'),
 raw.replace('9223372036854775807','9.223372036854775807e18'),raw.replace('["string","null"]','["null","string"]'),
 raw.replace('"additionalProperties":false','"additionalProperties":true'),
 raw.replace('"required":["request"]','"required":["request","extra"]'),
 mix.replace('{"type":"string"}','{"type":"unrecognized"}'),
 mix.replace('["batch","request"]','["request","batch"]'),
 raw.replace('2020-12/schema','bogus'),raw.replace('"maxItems":2','"maxItems":2,"maxItems":2'),
]) assert.equal(project(bad,true),null,bad);
assert.equal(noSource(raw,true),null);
render(raw,true);const root='studio-locked-api-request-object';
assert.equal(el(root).hidden,false);assert.equal(el(root+"-port").textContent,"request");assert.equal(el(root+"-fields").nodes.length,3);
vm.runInContext("clearLockedAPI()",env);assert.equal(el(root).hidden,true);assert.equal(el(root+"-port").textContent,"");assert.deepEqual(el(root+"-fields").nodes,[]);
assert(js.indexOf('if (stale() || current.signal.aborted) return;',js.indexOf('const data = await response.json();',js.indexOf('function clearLockedAPI()')))<js.indexOf('renderLockedObjectFields(data.input_schema_json,true)'));
assert.match(js,/el\("studio-locked-api-input"\)\.textContent = data\.input_schema_json;[^;]*;\s*if \(method === "POST"\) renderLockedObjectFields\(data\.input_schema_json,true\)/);
console.log("Studio locked request object: exact native schema, readable bounded fields/int64/null, ambiguous/malformed/legacy fallback, clear and stale guards.");
