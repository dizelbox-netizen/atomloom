"use strict";
const fs=require("node:fs"),assert=require("node:assert/strict"),vm=require("node:vm");
const source=fs.readFileSync(process.argv[2],"utf8"),html=fs.readFileSync(process.argv[3],"utf8");
const block=source.slice(source.indexOf('const selectedTable ='),source.indexOf('const carryPanel ='));
assert(block.includes('function selectedRecordGrid(')&&!block.includes('innerHTML')&&!block.includes('fetch('));
assert(source.includes('tableCapture = ordinaryCarry && wantsPlainText && sample === inputs.value'));
assert(source.includes('armSelectedTable(data,tableCapture)'));
const clearResultSource=source.slice(source.indexOf('function clearResult() {'),source.indexOf('\n}',source.indexOf('function clearResult() {')));
assert(clearResultSource.includes('clearGenericCarry();')&&clearResultSource.includes('clearSelectedTable();'));
for(const id of ["studio-selected-table","studio-selected-table-output","studio-selected-table-show","studio-selected-table-status","studio-selected-table-region","studio-selected-table-pager","studio-selected-table-prev","studio-selected-table-next"])assert(html.includes('id="'+id+'"'));
const els=new Map(),nav=[];
function node(tag){
 return {tag, handlers:{},value:"", hidden:false,open:false, disabled:false,textContent:"",children:[],
  addEventListener(name,fn){this.handlers[name]=fn},append(...xs){this.children.push(...xs)},
  replaceChildren(...xs){this.children=xs;this.value=xs[0]?.value??""}};
}
function el(id){if(!els.has(id))els.set(id,node(id));return els.get(id);}
const context=vm.createContext({el,Blob,TextEncoder,document:{createElement:node},window:{addEventListener(k,f){if(k==="hashchange")nav.push(f);}},
 importer:el("importer"),revision:0,formula:{value:"source"},inputs:{value:"{}"},location:{hash:"#editor"},
 controller:null,exactVisualPin:s=>/^[a-f0-9]{64}$/.test(s),REQUEST_LIMIT:1048576,genericCarrySpecialScope:()=>false});
vm.runInContext(block,context);
const panel=el("studio-selected-table"), select=el("studio-selected-table-output"), show=el("studio-selected-table-show");
const region=el("studio-selected-table-region"), status=el("studio-selected-table-status");
const pager=el("studio-selected-table-pager"),prev=el("studio-selected-table-prev"),next=el("studio-selected-table-next");
function arm(raw){
 context.data={hash:"a".repeat(64),outputs:raw,graph:{outputs:{chosen:"records",other:"records",n:"int64"}}};
 vm.runInContext('armSelectedTable(data,{revision,epoch:selectedTableEpoch,source:formula.value,sample:inputs.value,route:location.hash})',context);
 panel.open=true;
}
arm('{"other":[5],"chosen":[{"a":null,"b":-9223372036854775808,"c":"<b>hi</b>","d":[]},{"a":"null","b":9223372036854775807,"c":"","o":{"unseen":"private"}},{"b":0}],"n":10}');
assert.equal(region.children.length,0);assert.equal(show.disabled,true);
assert.deepEqual(select.children.map(e=>e.value),["","chosen","other"]);
select.value="chosen";select.handlers.change();assert.equal(show.disabled,false);assert.equal(region.children.length,0);
show.handlers.click();
const table=region.children[0];assert.equal(table.children[0].textContent,"chosen");
assert.deepEqual(table.children[1].children[0].children.map(e=>e.textContent),["a","b","c","d","o"]);
assert.deepEqual(table.children[2].children.map(r=>r.children.map(e=>e.textContent)),[
 ["null","-9223372036854775808",'"<b>hi</b>"',"Массив","Нет поля"],
 ['"null"',"9223372036854775807",'""',"Нет поля","Объект"],
 ["Нет поля","0","Нет поля","Нет поля","Нет поля"],
]);
for (const raw of ['{"chosen":[{"n":9223372036854775808}]}','{"chosen":[{},null]}','{"chosen":[{"x":1,"x":2}]}',
 JSON.stringify({chosen:Array.from({length:513},()=>({x:0}))}),
 JSON.stringify({chosen:[Object.fromEntries(Array.from({length:13},(_,i)=>["x"+i,i]))]}),
 JSON.stringify({chosen:[{x:"a".repeat(257)}]})]){
 arm(raw);select.value="chosen";select.handlers.change();show.handlers.click();
 assert.equal(region.hidden,true);assert.match(status.textContent,/не показана/);
}
// Full validation and inclusive visible range, global column union from the last page.
const rows=()=>region.children[0].children[2].children.map(r=>r.children.map(e=>e.textContent));
const headers=()=>region.children[0].children[1].children[0].children.map(e=>e.textContent);
function choose(raw){arm(raw);select.value="chosen";select.handlers.change();assert(region.hidden&&pager.hidden);show.handlers.click();}
choose(JSON.stringify({chosen:Array.from({length:21},(_,i)=>({i}))}));
assert.equal(rows().length,20);assert.equal(status.textContent,"Строки 1–20 из 21.");
assert(!pager.hidden&&prev.disabled&&!next.disabled);
next.handlers.click();assert.deepEqual(rows(),[["20"]]);assert.equal(status.textContent,"Строки 21–21 из 21.");
assert(!prev.disabled&&next.disabled);
next.handlers.click();assert.deepEqual(rows(),[["20"]]); // Even a synthetic extra click cannot overflow.
prev.handlers.click();assert.equal(rows().length,20);assert(prev.disabled&&!next.disabled);
const sparse=Array.from({length:41},(_,i)=>i===0?'{"n":-9223372036854775808,"a":null}':i===40?'{"n":9223372036854775807,"z":"null"}':JSON.stringify({n:i}));
choose('{"chosen":['+sparse.join(",")+']}');
assert.deepEqual(headers(),["a","n","z"]);
assert.deepEqual(rows()[0],["null","-9223372036854775808","Нет поля"]);
next.handlers.click();assert.equal(status.textContent,"Строки 21–40 из 41.");assert.equal(rows().length,20);
assert.deepEqual(headers(),["a","n","z"]);assert.deepEqual(rows()[0],["Нет поля","20","Нет поля"]);
next.handlers.click();assert.deepEqual(rows(),[["Нет поля","9223372036854775807",'"null"']]);assert.equal(status.textContent,"Строки 41–41 из 41.");
prev.handlers.click();prev.handlers.click();assert.equal(rows().length,20);
choose(JSON.stringify({chosen:Array.from({length:512},(_,i)=>({i}))}));
for(let i=1;i<26;i++)next.handlers.click();
assert.equal(status.textContent,"Строки 501–512 из 512.");assert.equal(rows().length,12);assert.deepEqual(rows().at(-1),["511"]);assert(next.disabled);
assert.equal(context.data.outputs,JSON.stringify({chosen:Array.from({length:512},(_,i)=>({i}))}));
// Refuse even a late malformed row before page 1 can be rendered.
const many=Array.from({length:40},(_,i)=>JSON.stringify({x:i}));
for(const last of ['{"x":1,"x":2}','{"x":9223372036854775808}','null','{"x":"'+("a".repeat(257))+'"}']){
 choose('{"chosen":['+[...many,last].join(",")+']}');
 assert(region.hidden&&pager.hidden&&prev.disabled&&next.disabled);assert.equal(region.children.length,0);assert.match(status.textContent,/не показана/);
}
const wide=Array.from({length:40},(_,i)=>Object.fromEntries([[String(i%12),i]]));wide.push({"13th":1});
choose(JSON.stringify({chosen:wide}));assert(region.hidden&&pager.hidden);assert.match(status.textContent,/не показана/);
choose(JSON.stringify({chosen:Array.from({length:101},()=>({x:"z".repeat(201),y:"z".repeat(201),z:"z".repeat(251)}))}));
assert(region.hidden&&pager.hidden);assert.match(status.textContent,/не показана/);
// No old page survives a changed editor, output choice, next run or route.
choose(JSON.stringify({chosen:Array.from({length:41},(_,i)=>({i}))}));
next.handlers.click();context.inputs.value='{"changed":true}';next.handlers.click();
assert(region.hidden&&pager.hidden&&prev.disabled&&next.disabled);assert.equal(region.children.length,0);
context.inputs.value="{}";
choose(JSON.stringify({chosen:Array.from({length:41},(_,i)=>({i}))}));
next.handlers.click();select.value="other";select.handlers.change();
assert(region.hidden&&pager.hidden);prev.handlers.click();assert(region.hidden);
choose(JSON.stringify({chosen:Array.from({length:41},(_,i)=>({i}))}));
next.handlers.click();arm('{"chosen":[{"fresh":1}]}');assert(region.hidden&&pager.hidden);prev.handlers.click();assert(region.hidden);
choose(JSON.stringify({chosen:Array.from({length:41},(_,i)=>({i}))}));
context.location.hash="#compose";nav.forEach(f=>f());next.handlers.click();
assert(panel.hidden&&region.hidden&&pager.hidden);context.location.hash="#editor";
arm('{"chosen":[]}'); select.value="chosen";select.handlers.change();show.handlers.click();
assert.equal(status.textContent,"Нет строк.");
nav.forEach(f=>f());context.location.hash="#editor";nav.forEach(f=>f());
assert.equal(panel.hidden,true);assert.equal(show.disabled,true);assert.equal(region.children.length,0);
arm('{"chosen":[{"n":1}]}');select.value="chosen";select.handlers.change();context.inputs.value='{"changed":true}';show.handlers.click();
assert.equal(region.hidden,true);
console.log("Selected table: exact sparse/signed cells, 21/41/512 rows paginated, full union and late invalid refusal, stale paging blocked, raw JSON unchanged");
