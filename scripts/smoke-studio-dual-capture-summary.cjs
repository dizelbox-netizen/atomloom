const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const {tmpdir} = require("node:os");
const path = require("node:path");
const {execFileSync} = require("node:child_process");

const [asset, html, cli, example] = process.argv.slice(2);
const body = fs.readFileSync(asset,"utf8");
const page = fs.readFileSync(html,"utf8");
assert.match(page, /id="studio-dual-capture-summary"[^>]* hidden lang="ru"/);
assert(page.indexOf('id="studio-dual-capture-summary"') < page.indexOf('id="result"'));
assert.match(body,/function clearResult\(\) \{\n(?:  clear[A-Za-z]+\(\);\n)*  clearDualCaptureSummary\(\);/);
assert.match(body,/renderDualCaptureSummary\(data,transferTicket\)/);
const flow = path.join(example,"flow.loom");
const source = fs.readFileSync(flow,"utf8");
const samplePath = path.join(example,"input.json");
const sample = fs.readFileSync(samplePath,"utf8");
const hash = "9340cf9b1351890ec55631de37f97a1077264e9468896deee7aa9c1659703bc5";
assert.equal(JSON.parse(execFileSync(cli,["contract-text",flow])).plan_hash,hash);
const run = input => execFileSync(cli,["run-text",flow,"--input",input],{encoding:"utf8"});
const raw = run(samplePath);
assert.match(raw,/9223372036854775807/);
const model = new Map(), listeners = new Map();
const eventTarget = key => ({ addEventListener(name,callback){listeners.set(key+":"+name,callback);} });
const el = id => {
  if (!model.has(id)) model.set(id,{hidden:true,textContent:"", ...eventTarget(id)});
  return model.get(id);
};
const context = {el,window:eventTarget("window"),importer:eventTarget("importer"),
  location:{hash:"#dual-saved-pagination"}, formula:{value:source}, inputs:{value:sample},
  revision:1, localDocumentStaged:null, kirovMode:false,
  fetch(){throw Error("No requests in the summary");}};
const chunk = (from,to) => body.slice(body.indexOf(from),body.indexOf(to));
vm.runInNewContext(chunk("function galleryFields(","function galleryText(")+
  chunk("const DUAL_CAPTURE_PLAN","function clearResult()"),context);
const section = el("studio-dual-capture-summary");
const rows = ["a","b"].map(side=>el("studio-dual-capture-"+side));
const graph = {outputs:{source_a:"object",source_b:"object"}};
const ticket = {source,sample,revision:1,route:context.location.hash};
const base = {hash,graph,outputs:raw};
const paint = (data=base,stamp=ticket) => {
  context.clearDualCaptureSummary();
  context.renderDualCaptureSummary(data,stamp);
};
paint();
assert(!section.hidden);
assert.match(rows[0].textContent, /Источник A: страниц прочитано 2, объявлений найдено 2.+уже встречалась/);
assert.match(rows[1].textContent, /Источник B: страниц прочитано 2, объявлений найдено 2.+нет ссылки/);
assert(!rows.some(x=>/922337|https:\/\//.test(x.textContent)));
assert.equal(base.outputs,raw);
for (const control of [
  ["window:hashchange"], ["importer:change"], ["studio-import-workspace:change"], ["builtin-example:change"],
]) {
  paint(); listeners.get(control[0])(); assert(section.hidden && rows.every(x=>x.textContent===""));
}
const alter = update => {
  // Restore the exact signed value after test-side JSON.parse/stringify.
  const candidate = JSON.parse(raw);
  update(candidate);
  return {...base,outputs:JSON.stringify(candidate).replaceAll("9223372036854776000","9223372036854775807")};
};
for (const data of [
  {...base,hash:"0".repeat(64)}, {...base,graph:{outputs:{...graph.outputs,extra:"object"}}},
  {...base,outputs:"x".repeat(96*1024+1)}, {...base,outputs:"{"},
  alter(x=>x.source_b.reason="unknown"),
  alter(x=>x.source_b.debug="secret"),
  alter(x=>x.source_b.next_cursor="https://a.example.test/not-empty"),
  alter(x=>x.source_a.next_cursor="https://a.example.test/not-repeat"),
  alter(x=>x.source_a.rounds=1), alter(x=>x.source_a.positives[0].price="2"),
  alter(x=>x.source_a.positives[0].cursor="https://a.example.test/foreign"),
  alter(x=>x.source_b.positives=Array(65).fill(x.source_b.positives[0])),
  alter(x=>x.source_a.visited.push(x.source_a.visited[0])),
]) {
  paint(data); assert(section.hidden && rows.every(x=>x.textContent===""));
}
for (const invalid of [null,{...ticket,revision:0},{...ticket,route:"#elsewhere"},
  {...ticket,source:source+" "},{...ticket,sample:sample+" "}]) {
  paint(base,invalid); assert(section.hidden);
}
const scratch = fs.mkdtempSync(path.join(tmpdir(),"al-dual-summary-smoke-"));
try {
  const input = path.join(scratch,"capture.json");
  const check = (build,expected) => {
    const capture = JSON.parse(sample);
    build(capture);
    const generated = JSON.stringify(capture).replaceAll("9223372036854776000","9223372036854775807");
    fs.writeFileSync(input,generated);
    context.inputs.value=generated;
    paint({...base,outputs:run(input)},{...ticket,sample:generated});
    assert(!section.hidden);
    assert.match(rows[0].textContent,expected);
  };
  check(x=>x.a_start="https://a.example.test/not-saved", /прочитано 0, объявлений найдено 0.+нет в переданных/);
  check(x=>{
    const cursor = i=>"https://a.example.test/cap"+i;
    x.a_start=cursor(1);
    x.a_pages=Array.from({length:5},(_,i)=>({cursor:cursor(i+1),link:i<4?'<'+cursor(i+2)+'>; rel="next"':""}));
    x.a_observations=[];
  }, /прочитано 4, объявлений найдено 0.+предел/);
} finally { fs.rmSync(scratch,{recursive:true,force:true}); }
console.log("Studio dual capture: native fixture and four terminal labels, static inert summary, raw exact integer, no stale/malformed display.");
