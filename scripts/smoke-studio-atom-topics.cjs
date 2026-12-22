"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const assets = path.join(__dirname, "../studio/assets");
const html = fs.readFileSync(path.join(assets, "index.html"), "utf8");
const js = fs.readFileSync(path.join(assets, "studio.js"), "utf8");
const topics = /<select id="studio-atom-topic"[^>]*>([\s\S]*?)<\/select>/.exec(html);
assert.ok(topics);
const options = [...topics[1].matchAll(/<option value="([^"]*)">[^<]+<\/option>/g)]
  .map(([, value]) => ({value}));
assert.deepEqual(options.map(row => row.value), ["", "mail.", "geo.", "records.", "time.", "money.", "csv.", "xml."]);

function element(value = "") {
  return {
    value, children: [], events: {}, disabled: false, isConnected:true, attrs:{},
    setAttribute(name,value) { this.attrs[name]=value; },
    addEventListener(name, callback) { this.events[name] = callback; },
    append(...values) { this.children.push(...values); },
    replaceChildren(...values) { this.children = values; },
    querySelector() { return button; }, focus() {}, scrollIntoView() {},
  };
}
const button = element();
const topic = Object.assign(element(), {options});
const text = element();
const inputs = element("rows:records");
const output = element("records");
const previous = element(), next = element(), results = element(), status = element();
const catalog = element(), form = element();
const ui = {
  "studio-atom-search": form, "studio-atom-topic": topic, "studio-atom-text": text,
  "studio-atom-input": inputs, "studio-atom-output": output, "studio-atom-status": status,
  "studio-atom-previous": previous, "studio-atom-next": next, "studio-atom-results": results,
  "studio-atom-catalog": catalog,
};
const operation = "records.contains_fields@1.0.0";
const atom = {name:"records.contains_fields", version:"1.0.0", effect:"pure",
              inputs:{rows:"records",fields:"object"}, output:"bool"};
const second={name:"records.where_equal",version:"1.0.0",effect:"pure",
  inputs:{rows:"records",field:"string",equals:"string"},output:"records"};
const deniedEffect={...atom,name:"fixture.non_pure",effect:"read"};
const deniedCapability={...atom,name:"fixture.capability",capabilities:["fixture.read"]};
const domainLike={...atom,name:"fixture.restricted_domain"};
const calls = [], navigation = {};
let detailReply=(item)=>({ok:true,json:async()=>({atom:item,summary:"Exact native descriptor"})});
const location = {hash:""};
const ctx = vm.createContext({
  AbortController, location, openExactAtomCatalog: null, el(id) { assert.ok(ui[id]); return ui[id]; },
  document:{createElement:()=>element()}, requestAnimationFrame(fn){fn();},
  window:{setTimeout(){return 1;},clearTimeout(){},addEventListener(name,fn){navigation[name]=fn;}},URL,
  async fetch(url, options) {
    assert.equal(url, "/api/authoring");
    assert.equal(options.credentials, "same-origin");
    const body = JSON.parse(options.body);
    calls.push(body);
    if (body.action==="atom_detail") return detailReply(body.operation===operation ? atom : second,options);
    return {ok:true,json:async()=>({page:{atoms:body.query.after?[second]:[atom,deniedEffect,deniedCapability,domainLike],total:30,
      ...(body.query.after ? {} : {next:operation})}})};
  },
});
const start = js.lastIndexOf("(() => {", js.indexOf('const form = el("studio-atom-search");'));
const end = js.indexOf("// A read-only projection of the compiled plan.", start);
assert.ok(start >= 0 && end > start);
vm.runInContext(js.slice(start,end),ctx);

async function run() {
  topic.value = "records.";
  topic.events.change();
  assert.equal(text.value,"records.");
  assert.equal(calls.length,0);
  form.events.submit({preventDefault() {}});
  await new Promise(resolve=>setImmediate(resolve));
  assert.deepEqual(calls[0].query,{text:"records.",inputs:{rows:"records"},limit:24,output:"records"});
  assert.equal(next.disabled,false);
  next.events.click();
  await new Promise(resolve=>setImmediate(resolve));
  assert.deepEqual(calls[1].query,{...calls[0].query,after:operation});
  assert.equal(next.disabled,true);
  assert.equal(previous.disabled,false);

  text.value="contains_fields";
  text.events.input();
  assert.equal(topic.value,"");
  assert.equal(calls.length,2,"custom text edit must not trigger search");
  form.events.submit({preventDefault(){}});
  await new Promise(resolve=>setImmediate(resolve));
  assert.deepEqual(calls[2].query,{text:"contains_fields",inputs:{rows:"records"},limit:24,output:"records"});

  await ctx.openExactAtomCatalog(operation);
  assert.deepEqual(calls[3],{action:"atom_detail",operation});
  assert.equal(location.hash,"catalog");
  location.hash="#catalog"; // A real browser normalizes the assigned fragment.
  assert.equal(catalog.open,true);
  assert.equal(results.children[0].children[0].textContent,operation);
  assert.equal(text.value,"contains_fields");
  assert.equal(topic.value,"");
  const row=()=>results.children[0];
  const buttonFor=row=>row.children[2];
  const panelFor=row=>row.children[3];
  const tick=()=>new Promise(resolve=>setImmediate(resolve));
  const secondKey=second.name+"@"+second.version;
  form.events.submit({preventDefault() {}}); await tick();
  const first=row(), firstButton=buttonFor(first);
  for (const child of results.children.slice(1,3)) assert.equal(child.children.length,2);
  const restricted=results.children[3];
  detailReply=()=>({ok:false,json:async()=>({code:"source_unavailable"})});
  await buttonFor(restricted).events.click(); // server-only metadata restriction
  assert.match(panelFor(restricted).children[0].textContent,/Не удалось открыть/);
  detailReply=(item)=>({ok:true,json:async()=>({atom:item,summary:"Exact native descriptor"})});
  assert.equal(firstButton.type,"button");
  assert.match(firstButton.attrs["aria-label"],/records.contains_fields@1.0.0/);
  let count=calls.length;
  await firstButton.events.click();
  assert.deepEqual(calls.slice(count),[{action:"atom_detail",operation}]);
  assert.equal(row(),first);
  assert.equal(firstButton.attrs["aria-expanded"],"true");
  assert.equal(panelFor(first).children[0].children[0].children[0].textContent,operation);
  assert.match(panelFor(first).children[0].children[0].children[1].textContent,/rows: records.*Результат: bool/);
  assert.equal(panelFor(first).children[0].children[0].children[2].textContent,"Exact native descriptor");
  count=calls.length;
  await firstButton.events.click();
  assert.equal(calls.length,count);
  assert(panelFor(first).hidden);
  let done,signal;
  detailReply=(item,options)=>new Promise(resolve=>{signal=options.signal; done=()=>resolve({ok:true,json:async()=>({atom:item})});});
  const held=firstButton.events.click();
  next.events.click(); await tick();
  assert(signal.aborted && panelFor(first).hidden);
  done(); await held;
  const later=row();
  assert.equal(later.children[0].textContent,secondKey);
  assert.equal(previous.disabled,false);
  assert.equal(next.disabled,true);
  const heldAgain=buttonFor(later).events.click();
  navigation.hashchange({newURL:"http://127.0.0.1/#editor"});
  navigation.hashchange({newURL:"http://127.0.0.1/#catalog"});
  done(); await heldAgain;
  assert(signal.aborted && panelFor(later).hidden);
  const heldOnClose=buttonFor(later).events.click();
  catalog.open=false;
  catalog.events.toggle();
  catalog.open=true;
  catalog.events.toggle();
  done(); await heldOnClose;
  assert(signal.aborted && panelFor(later).hidden);
  detailReply=()=>({ok:false,json:async()=>({private:"private-marker"})});
  await buttonFor(later).events.click();
  assert.match(panelFor(later).children[0].textContent,/Не удалось открыть/);
  assert(!panelFor(later).children[0].textContent.includes("private-marker"));
  detailReply=()=>({ok:true,json:async()=>({atom,summary:"wrong atom"})});
  await buttonFor(later).events.click(); // close previous failure
  await buttonFor(later).events.click(); // wrong identity rejected
  assert.match(panelFor(later).children[0].textContent,/Не удалось открыть/);
  await buttonFor(later).events.click();
  detailReply=(item)=>({ok:true,json:async()=>({atom:item,summary:"Typed filter"})});
  count=calls.length;
  await buttonFor(later).events.click();
  assert.deepEqual(calls.slice(count),[{action:"atom_detail",operation:secondKey}]);
  assert.match(panelFor(later).children[0].children[0].children[1].textContent,/field: string.*Результат: records/);
  assert.equal(text.value,"contains_fields");
  previous.events.click(); await tick();
  assert.equal(row().children[0].textContent,operation);
  console.log("Studio atom topics: explicit query only, typed pagination, exact row detail, stale rejection, errors and existing inspector preserved.");
}
run().catch(error=>{console.error(error);process.exitCode=1;});
