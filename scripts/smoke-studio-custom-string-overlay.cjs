const assert = require("node:assert/strict");
const fs = require("node:fs"), vm = require("node:vm");
const js = fs.readFileSync(process.argv[2], "utf8");
const cut = (from,to) => js.slice(js.indexOf(from),js.indexOf(to,js.indexOf(from)));
let click, reads=0, sends=0, dispatches=0, release;
const nodes = new Map();
const elem = id => { if (!nodes.has(id)) nodes.set(id,{value:"",hidden:true,addEventListener(){}}); return nodes.get(id); };
const file = { size: 8 };
const sample = '{"text":"before","sibling":"unchanged","raw":9223372036854775807}';
const ctx = {
  el:elem, Blob, AbortController, Event: class {}, INPUT_LIMIT:512*1024, REQUEST_LIMIT:1024*1024,
  sampleTextApply:{addEventListener(name,handler){assert.equal(name,"click");click=handler;}},
  sampleTextContract:{custom:true,gallery:null,kinds:{text:"string",sibling:"string"},ports:["text","sibling"],source:"loom"},
  sampleTextPort:{value:"text",addEventListener(){}}, sampleTextPicker:{files:[file],addEventListener(){}}, sampleTextPanel:{open:true,addEventListener(){}},
  sampleTextStatus:{textContent:""}, sampleTileFiles:[], sampleTextRequest:null, sampleTextHistory:null,
  localDocumentStaged:"", kirovMode:false, revision:1, formula:{value:"loom",addEventListener(){}},
  location:{hash:"#editor"},
  inputs:{value:sample,addEventListener(){},dispatchEvent(){dispatches++;}},
  syncSampleText(){}, sampleLedgerCSV(){return false;}, worksheetZIPExample(){return false;},
  sampleDocumentFormat(){return null;}, inventoryFileKind(){return "";}, sampleGeoJSONName(){return false;},
  sampleININame(){return false;}, BUILTIN_EXAMPLES:new Map(), THREE_CSV_GALLERY:"three-csv",
  window:{setTimeout,clearTimeout,addEventListener(){}},
  exactReplayUTF8(selected,cap){
    assert.equal(selected,file); assert.equal(cap,256*1024); reads++;
    return new Promise(resolve=>{release=resolve;});
  },
  fetch(){sends++;throw new Error("must not fetch");},
};
vm.runInNewContext(cut("function stageCustomStringSample(", "function sampleOrientedJPEG(") +
  cut("let customStringOverlay", 'window.addEventListener("hashchange"') +
  'this.currentOverlay = currentCustomStringOverlay; this.takeOverlay = takeCustomStringOverlay; this.bump = () => orientedJPEGRouteEpoch++;' +
  cut('sampleTextApply.addEventListener("click"', 'sampleTextUndo.addEventListener("click"') +
  "; this.oldStage = stageDocumentSample;",ctx);
(async()=>{
  assert.equal(reads,0);
  const apply=click();
  release("a,b\r\n1,2");
  await apply;
  assert.equal(ctx.inputs.value,sample);
  const overlay = ctx.currentOverlay();
  assert.equal(overlay.sample,sample.replace('"before"',JSON.stringify("a,b\r\n1,2")));
  assert.equal(ctx.localDocumentStaged,"");
  assert.equal(sends,0); assert.equal(dispatches,0); assert.equal(ctx.sampleTextHistory,null);
  assert(ctx.takeOverlay(overlay));
  assert(!ctx.takeOverlay(overlay));
  assert.equal(ctx.currentOverlay(),null);
  const stale=click();
  ctx.location.hash="#catalog";ctx.bump();
  ctx.location.hash="#editor";ctx.bump();
  release("cannot land");await stale;
  assert.equal(ctx.inputs.value,sample);assert.equal(ctx.currentOverlay(),null);
  assert.equal(sends,0);assert.equal(dispatches,0);
  assert.equal(ctx.oldStage('{"docx_base64":"old"}',"UEsD","docx_base64",["docx_base64"]),
    '{"docx_base64":"UEsD"}');
  console.log("custom Apply correct port/text, exact one-shot sample, no sticky marker, away/back stale, no fetch; stock helper compatibility");
})().catch(error=>{console.error(error);process.exitCode=1;});
