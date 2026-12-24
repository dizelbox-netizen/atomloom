"use strict";
const fs=require("node:fs"),assert=require("node:assert/strict"),vm=require("node:vm");
const js=fs.readFileSync(process.argv[2],"utf8"),html=fs.readFileSync(process.argv[3],"utf8");
const block=js.slice(js.indexOf('const selectedTable ='),js.indexOf('const carryPanel ='));
assert(block.includes("function selectedTableFilterPredicate(")&&!block.includes("fetch(")&&!block.includes("innerHTML"));
const ids=["filter","filter-column","filter-mode","filter-value","filter-apply","filter-reset","filter-status"];
for(const k of ids)assert(html.includes('id="studio-selected-table-'+k+'"'));
const els=new Map(),nav=[];
function node(tag){return {tag,handlers:{},value:"",hidden:false,open:false,disabled:false,textContent:"",children:[],
 addEventListener(k,f){this.handlers[k]=f},append(...xs){this.children.push(...xs)},
 replaceChildren(...xs){this.children=xs;this.value=xs[0]?.value??""}};}
function el(id){if(!els.has(id))els.set(id,node(id));return els.get(id);}
const c=vm.createContext({el,Blob,TextEncoder,document:{createElement:node},window:{addEventListener(k,f){if(k==="hashchange")nav.push(f)}},
 importer:el("importer"),revision:0,formula:{value:"source"},inputs:{value:"{}"},location:{hash:"#editor"},controller:null,
 exactVisualPin:s=>/^[a-f0-9]{64}$/.test(s),REQUEST_LIMIT:1048576,genericCarrySpecialScope:()=>false});
vm.runInContext(block,c);
const get=k=>el("studio-selected-table-"+k);
const panel=el("studio-selected-table"),col=get("filter-column"),mode=get("filter-mode"),query=get("filter-value"),
 apply=get("filter-apply"),reset=get("filter-reset"),filter=get("filter"),notice=get("filter-status"),status=get("status"),
 output=get("output"),show=get("show"),region=get("region"),pager=get("pager"),prev=get("prev"),next=get("next");
function arm(raw){
 c.data={hash:"a".repeat(64),outputs:raw,graph:{outputs:{chosen:"records",other:"records"}}};
 vm.runInContext('armSelectedTable(data,{revision,epoch:selectedTableEpoch,source:formula.value,sample:inputs.value,route:location.hash})',c);
 panel.open=true;output.value="chosen";output.handlers.change();show.handlers.click();
}
function rows(){return region.children[0].children[2].children.map(r=>r.children.map(e=>e.textContent))}
function set(column,m,v){
 const option=col.children.find(x=>x.textContent===column);assert(option);
 col.value=option.value;col.handlers.change();mode.value=m;mode.handlers.change();
 query.value=v;query.handlers.input();apply.handlers.click();
}
const raw='{"chosen":[{"n":-9223372036854775808,"x":null},{"n":9223372036854775807,"x":"null"},{"n":"9223372036854775807","x":false},{"n":9223372036854775806,"x":"false"},{"n":0},{"n":0,"x":""},{"n":0,"x":"a\\nb"},{"n":0,"x":{"hidden":"null"}},{"n":0,"x":[]},{"n":0,"x":null},{"n":0,"x":null}],"other":[]}';
arm(raw);assert(!filter.hidden&&apply.disabled);
set("n","int64","9223372036854775807");assert.deepEqual(rows(),[["9223372036854775807",'"null"']]);
set("n","int64","-9223372036854775808");assert.deepEqual(rows(),[["-9223372036854775808","null"]]);
set("n","string","9223372036854775807");assert.deepEqual(rows(),[['"9223372036854775807"',"false"]]);
set("x","bool","false");assert.deepEqual(rows(),[['"9223372036854775807"',"false"]]);
set("x","string","false");assert.deepEqual(rows(),[["9223372036854775806",'"false"']]);
set("x","string","");assert.deepEqual(rows(),[["0",'""']]);
set("x","contains","\nb");assert.deepEqual(rows(),[["0",'"a\\nb"']]);
set("x","string","a\nb");assert.equal(rows().length,1);
set("x","null","");assert.equal(rows().length,3);assert(query.disabled);
set("x","missing","");assert.deepEqual(rows(),[["0","Нет поля"]]);assert(query.disabled);
set("x","contains","null");assert.deepEqual(rows(),[["9223372036854775807",'"null"']]);
for(const bad of ["01","-0","9223372036854775808","-9223372036854775809","+1","1e0","1\n"]){
 set("n","int64",bad);assert.match(notice.textContent,/не применён/);assert.deepEqual(rows(),[["9223372036854775807",'"null"']]);
}
set("x","bool","False");assert.match(notice.textContent,/не применён/);
set("x","string","é".repeat(129));assert.match(notice.textContent,/не применён/);
set("x","string","\ud800");assert.match(notice.textContent,/не применён/);
set("x","contains","literal no result");assert(region.hidden&&pager.hidden&&prev.disabled&&next.disabled);assert.match(status.textContent,/Совпадений 0 из 11/);assert(!filter.hidden);
reset.handlers.click();assert.equal(rows().length,11);assert.equal(status.textContent,"Строки 1–11 из 11.");assert.equal(c.data.outputs,raw);
// Filter before pagination: first match appears only in the second unfiltered page.
const sparse=Array.from({length:512},(_,i)=>i<21?{id:i}:{id:i%2?"odd":"even",late:true});
const large=JSON.stringify({chosen:sparse});arm(large);
set("late","bool","true");assert.equal(rows().length,20);assert.match(status.textContent,/Совпадений 491 из 512/);
for(let j=0;j<25;j++)next.handlers.click();
assert.equal(rows().length,11);assert(next.disabled);assert.match(status.textContent,/481–491 из 491/);
set("id","string","odd");assert.equal(rows().length,20);assert(prev.disabled);
assert.match(status.textContent,/Совпадений 246 из 512/);
reset.handlers.click();assert.equal(rows().length,20);assert.match(status.textContent,/из 512/);assert.equal(c.data.outputs,large);
// Invalid column index must preserve existing full view, never coerce.
col.value="1e0";mode.value="missing";apply.handlers.click();assert.match(notice.textContent,/не применён/);assert.equal(rows().length,20);
set("late","bool","true");c.inputs.value='{"edited":true}';apply.handlers.click();assert(filter.hidden&&region.hidden&&pager.hidden);
c.inputs.value="{}";arm(raw);set("x","null","");output.value="other";output.handlers.change();assert(filter.hidden&&region.hidden);apply.handlers.click();assert(region.hidden);
arm(raw);set("x","null","");panel.open=false;panel.handlers.toggle();assert(filter.hidden&&region.hidden);reset.handlers.click();assert(region.hidden);
arm(raw);set("x","null","");c.location.hash="#compose";nav.forEach(f=>f());apply.handlers.click();assert(panel.hidden&&region.hidden&&filter.hidden);
c.location.hash="#editor";arm(raw);assert(!filter.hidden&&apply.disabled&&query.value==="");
console.log("PASS exact typed filters, all 512 rows before 20-row paging, sparse/duplicate matches, invalid and stale controls, unchanged raw JSON");
