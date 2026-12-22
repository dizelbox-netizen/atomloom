const {strict:assert} = require('node:assert');
const {execFileSync} = require('node:child_process');
const {webcrypto} = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const vm = require('node:vm');

const [cli, assets = 'studio/assets', examples = 'examples/kirov-saved-card-price-history'] = process.argv.slice(2);
assert(cli,'usage: node check-summary.cjs /path/to/atomloom [asset-dir [example-dir]]');
const js = fs.readFileSync(path.join(assets,'studio.js'),'utf8');
const from = (a,b) => {
  const start = js.indexOf(a), end = js.indexOf(b,start);
  assert(start >= 0 && end > start);
  return js.slice(start,end);
};
const source = fs.readFileSync(path.join(examples,'flow.loom'),'utf8');
const workspace = JSON.parse(fs.readFileSync(path.join(examples,'AtomLoom-Synthetic-Kirov-T2-Ready-Workspace.json'),'utf8'));
const initial = JSON.parse(workspace.inputs);
const temp = fs.mkdtempSync(path.join(os.tmpdir(),'atomloom-price-summary-check-'));
const run = input => {
  const f = path.join(temp,'sample.json');
  fs.writeFileSync(f,JSON.stringify(input));
  return execFileSync(cli,['run-text',path.join(examples,'flow.loom'),'--input',f],{encoding:'utf8',timeout:12000});
};
function nativeVariants() {
  const first = run(initial);
  const outside = structuredClone(initial);
  const a = outside.cards[0];
  a.html = a.html.replace('49.615433','51.615433');
  const b = outside.cards[1];
  b.id = b.id.replace('999980081','999980042');
  b.url = b.url.replace('999980081','999980042');
  b.html = b.html.replaceAll('999980081','999980042').replace('schema.org/InStock','schema.org/OutOfStock');
  const cap = structuredClone(initial);
  cap.cards[0].html = cap.cards[0].html.replace('3580001','9223372036854775807');
  const repeated = structuredClone(initial);
  const unchanged = repeated.state.price_history["m2bomber:999980042"][0];
  repeated.state.price_history["m2bomber:999980042"].unshift({...unchanged,at:unchanged.at-1});
  const noPhoto = structuredClone(initial);
  delete noPhoto.state.snapshot.find(row => row.id === "mirkvartir:999980042").photos;
  return [first,run(outside),run(cap),JSON.stringify(outside),JSON.stringify(cap),
    run(repeated),JSON.stringify(repeated),run(noPhoto),JSON.stringify(noPhoto)];
}

const elements = new Map();
const entity = () => ({hidden:true,events:{},children:[],textContent:'',append(child){this.children.push(child);},
  replaceChildren(...x){this.children=x;},addEventListener(name,cb){this.events[name]=cb;}});
const el = id => {if(!elements.has(id)) elements.set(id,entity());return elements.get(id);};
let digest = async bytes => Buffer.from(await webcrypto.subtle.digest('SHA-256',bytes)).toString('hex');
const ctx = vm.createContext({el,importer:entity(),window:entity(),document:{createElement:entity,createDocumentFragment:entity},
  formula:{value:source},inputs:{value:workspace.inputs},location:{hash:'#editor'},revision:3,kirovMode:false,localDocumentStaged:false,
  Blob,TextEncoder,crypto:webcrypto,INPUT_LIMIT:512<<10,fetch:()=>{throw Error('unexpected fetch');},hubReviewDigest:bytes=>digest(bytes)});

vm.runInContext(from('function galleryFields(','\nfunction ')+
  from('function exactCaptureInteger(','function stageExactHistoryCapture('),ctx);
vm.runInContext('const NEXT_STATE_PLAN = "'+js.match(/const NEXT_STATE_PLAN = "([0-9a-f]+)"/)[1]+'";'+
  'const HISTORY_CAPTURE_SOURCE = "'+js.match(/const HISTORY_CAPTURE_SOURCE = "([0-9a-f]+)"/)[1]+'";',ctx);
const dump = x => JSON.parse(JSON.stringify(x));
const clean = x => x.replaceAll('\u00a0',' ');
const out = (data,sample = workspace.inputs) => dump(ctx.historyChangeRows(data,sample)).map(cleanRow => cleanRow.map(clean));
const plan = vm.runInContext('NEXT_STATE_PLAN',ctx);
const receipt = outputs => ({hash:plan,outputs,graph:{inputs:{captured_at:'int64',cards:'records',state:'object'},
  outputs:{card_outcomes:'records',coverage:'string',new:'records',next_history:'object',next_snapshot:'records',
    next_state:'object',price_changes:'records',unobserved:'records'}}});
const preview = () => ({revision:ctx.revision,source:ctx.formula.value,sample:ctx.inputs.value,route:ctx.location.hash});

async function main() {
  const [latest,bothKinds,atCap,bothInputs,capInputs,repeated,repeatedInputs,noPhoto,noPhotoInputs] = nativeVariants();
  assert.deepEqual(out(latest),[
    ['МирКвартир','mirkvartir:999980081','Новое наблюдение','3 690 000 ₽'],
    ['M2Bomber','m2bomber:999980042','Цена изменилась','3 600 001 ₽ → 3 580 001 ₽'],
    ['МирКвартир','mirkvartir:999980042','Сохранено: карточка не передана','4 200 000 ₽'],
  ]);
  assert.deepEqual(out(bothKinds,bothInputs),[
    ['M2Bomber','m2bomber:999980042','Сохранено: текущее наблюдение вне полигона','3 600 001 ₽'],
    ['МирКвартир','mirkvartir:999980042','Сохранено: карточка не дала положительного наблюдения','4 200 000 ₽'],
  ]);
  assert.deepEqual(out(repeated,repeatedInputs),out(latest));
  assert.deepEqual(out(noPhoto,noPhotoInputs),out(latest));
  assert.equal(out(atCap,capInputs)[1][3],'3 600 001 ₽ → 9 223 372 036 854 775 807 ₽');
  for (const bad of [
    latest.replace('"after_price_rub":3580001','"after_price_rub":"3580001"'),
    latest.replace('"after_price_rub":3580001','"after_price_rub":3.58e6'),
    latest.replace('"after_price_rub":3580001','"after_price_rub":9223372036854775808'),
    latest.replace('"after_price_rub":3580001','"after_price_rub":3580001,"after_price_rub":3580002'),
    latest.replace('"coverage":"partial_saved_cards"','"coverage":"coverage_unverified"'),
    latest.replace('"price_changes":','"extra":0,"price_changes":'),
    latest.replace('"id":"mirkvartir:999980081"','"id":"mirkvartir:999980081\\n"'),
  ]) {
    assert.notEqual(bad,latest);
    assert.equal(ctx.historyChangeRows(bad,workspace.inputs),null);
  }

  const corruptions = [
    o => {o.next_history = null;},
    o => {o.next_snapshot = false;},
    o => {o.next_state = [];},
    o => {o.next_state.captured_at++;},
    o => {o.next_state.polygon[0].lat_e6++;},
    o => {o.next_state.snapshot[0].price_rub++;},
    o => {o.next_state.price_history["m2bomber:999980042"][0].price_rub++;},
    o => {delete o.new[0].title;},
    o => {delete o.unobserved[0].photos;},
    o => {o.unobserved[0].rogue = false;},
    o => {o.unobserved[0].price_rub++;},
    o => {o.price_changes[0].after_price_rub++;},
    o => {o.price_changes[0].before_price_rub++;},
    o => {o.unobserved = [];},
    o => {o.new = [];},
    o => {o.price_changes = [];},
    o => {
      // Consistent copies of a fabricated old history still fail against submitted prior.
      for (const h of [o.next_history,o.next_state.price_history]) h["m2bomber:999980042"][0].at++;
    },
    o => {
      // A coordinated history/snapshot/summary tamper cannot invent a
      // different price if contradictory to the retained prior.
      o.unobserved[0].price_rub++;
      o.next_snapshot[0].price_rub++;
      o.next_state.snapshot[0].price_rub++;
      for (const h of [o.next_history,o.next_state.price_history]) h["mirkvartir:999980042"][0].price_rub++;
    },
  ];
  for (const corrupt of corruptions) {
    const v = JSON.parse(latest);
    corrupt(v);
    assert.equal(ctx.historyChangeRows(JSON.stringify(v),workspace.inputs),null);
  }
  const alternate = structuredClone(initial);
  alternate.cards.reverse();
  assert.equal(ctx.historyChangeRows(latest,JSON.stringify(alternate)),null);
  const signal = new AbortController().signal, section = el('kirov-history-changes');
  const savedSample = ctx.inputs.value;
  await ctx.renderHistoryChanges(receipt(latest),preview(),signal);
  assert.equal(section.hidden,false);
  assert.equal(el('kirov-history-changes-rows').children[0].children.length,3);
  assert.equal(ctx.inputs.value,savedSample);

  ctx.window.events.hashchange();
  assert.equal(section.hidden,true);
  assert.equal(el('kirov-history-changes-rows').children.length,0);
  await ctx.renderHistoryChanges({...receipt(latest),hash:'0'.repeat(64)},preview(),signal);
  assert.equal(section.hidden,true);
  ctx.formula.value=source+'\n';
  await ctx.renderHistoryChanges(receipt(latest),preview(),signal);
  assert.equal(section.hidden,true);
  ctx.formula.value=source;

  let release;
  const realDigest = digest;
  digest = bytes => new Promise(resolve => {
    release=async()=>resolve(await realDigest(bytes));
  });
  const late=ctx.renderHistoryChanges(receipt(latest),preview(),signal);
  assert.equal(typeof release,'function');
  ctx.inputs.value='{}';ctx.revision++;
  ctx.clearHistoryChanges();
  ctx.inputs.value=savedSample;ctx.revision++;
  await release();
  await late;
  assert.equal(section.hidden,true);

  const later=ctx.renderHistoryChanges(receipt(latest),preview(),signal);
  ctx.window.events.hashchange(); // Be stale even if exact route bytes reappear.
  await release();
  await later;
  assert.equal(section.hidden,true);
  assert(js.includes('requested === "preview" && !wantsCompletion && !gpxOverlay && !overlay && !localDocumentStaged'));
  assert(js.includes('void renderHistoryChanges(data,transferTicket,current.signal);'));
  console.log('Native T2, both retained reasons, exact int64, shape and stale/render-without-requests checks passed.');
}
main().finally(()=>fs.rmSync(temp,{recursive:true,force:true})).catch(error=>{console.error(error);process.exitCode=1;});
