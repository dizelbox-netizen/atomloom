const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const {webcrypto, createHash} = require('node:crypto');
const {execFileSync} = require('node:child_process');
const [jsPath, reportPath, cli, root] = process.argv.slice(2);
const text = fs.readFileSync(jsPath, 'utf8');
const exact = fs.readFileSync(reportPath);
const sha = bytes => createHash('sha256').update(bytes).digest('hex');
const pin = '4289642601dd77ec2e9f1c1a5399a1c87b63cde80052077250713aa4d322bee8';
assert.equal(sha(exact), pin);
const bin = (...args) => execFileSync(cli,args);
const pack = root + '/hub-pack-review/inspection.pack.json';
const mapper = root + '/pinned-map/mapper.pack.json';
const lookup = root + '/pinned-map/lookup.pack.json';
const packArgs = p => [p,sha(fs.readFileSync(p))];
const previous = bin('hub-pack-review','--profile','v1','--target',...packArgs(pack),
                     '--pack',...packArgs(mapper),'--pack',...packArgs(lookup));
const path = require('node:path');
const scratch = fs.mkdtempSync(path.join(require('node:os').tmpdir(), 'atomloom-hub-view-'));
const previousPath = path.join(scratch,'stock-control.json');
let diff;
try {
  fs.writeFileSync(previousPath,previous,{mode:0o600});
  diff = bin('compare-hub-pack-reviews','--profile','v1','--baseline',...packArgs(previousPath),
             '--candidate',...packArgs(previousPath));
} finally {
  fs.rmSync(scratch,{recursive:true,force:true});
}
const elements = new Map();
const handlers = {};
let fetches = 0;
class El {
  constructor() {
    this.children = [];
    this.events = {};
    this.attrs = {};
    this.files = [];
    this.hidden = true;
    this.open = true;
    this.value = '';
  }
  replaceChildren() { this.value = ''; this.children.length = 0; }
  append(...children) { this.children.push(...children); }
  addEventListener(event,fn) { this.events[event] = fn; }
  setAttribute(name,val) { this.attrs[name] = val; }
  removeAttribute(name) { delete this.attrs[name]; }
  reset() {}
}
const el = id => {
  if (!elements.has(id)) elements.set(id,new El());
  return elements.get(id);
};
const ctx = {
  el, location:{hash:'#catalog'},
  document:{createElement:() => new El()},
  window:{addEventListener:(e,h) => handlers[e]=h},
  crypto:webcrypto, TextEncoder,TextDecoder,Uint8Array, URL,
  fetch:() => { fetches++; throw Error('unexpected fetch'); },
  STARTER_ID:/^[a-zA-Z][a-zA-Z0-9_-]{0,63}$/,
  STARTER_KINDS:["string","int64","bool","object","array","records","money","null"],
  isReceiptPin:v => typeof v === 'string' && /^[a-f0-9]{64}$/.test(v),
  addOption:(node,value,label) => node.append({value,label}),
};
vm.runInNewContext(text.slice(text.indexOf('async function exactReplayUTF8('),
                               text.indexOf('function validationBehaviorReceipt(')),ctx);
const by = name => el('hub-review-' + name);
const file = (bytes,read=async()=>Uint8Array.from(bytes).buffer) => ({size:bytes.length,arrayBuffer:read});
const submit = () => by('form').events.submit({preventDefault(){}});
const success = () => !by('regression').hidden;
const reject = () => {
  assert.equal(success(),false);
  assert.equal(by('comparison').hidden,true);
  assert.equal(by('result').hidden,true);
  assert.equal(by('regression-facts').children.length,0);
};
const wire = JSON.parse(exact);
const closed = x => Buffer.from(JSON.stringify(x)+'\n');
(async () => {
  by('file').files = [file(exact)];
  by('pin').value = pin;
  await submit();
  assert(success());
  assert(by('comparison').hidden && by('result').hidden);
  assert.equal(by('regression-facts').children[5].textContent,'1');
  assert.equal(by('regression-case').children.length,2);
  assert.equal(by('regression-outcomes').children[3].textContent,'Не совпал с ожиданием');
  by('regression-case').value='1';
  by('regression-case').events.change();
  assert.equal(by('regression-outcomes').children[3].textContent,'Совпал с ожиданием');
  by('pin').value = '0'.repeat(64);
  by('pin').events.input();
  reject();
  await submit(); reject();
  by('pin').value='';
  let packReads = 0;
  by('pack').files = [file(exact,()=>{packReads++;throw Error();})];
  await submit(); reject();
  assert.equal(packReads,0);
  by('pack').files = [];
  for (const forged of [
    closed({...wire,regressions:0}),closed({...wire,improvements:false}),
    closed({...wire,operation:'name@01.0.0'}),closed({...wire,baseline_plan_sha256:'x'.repeat(64)}),
    closed({...wire,cases:wire.cases.slice().reverse()}),closed({...wire,cases:[]}),
    closed({...wire,cases:[{...wire.cases[0],candidate:'constructor'}]}),
    closed({...wire,extra:'do not display'}),
    Buffer.from(exact.toString().replace('"schema":1','"schema":1,"schema":1')),
    Buffer.alloc(512*1024+1,32),
  ]) {
    by('file').files = [file(forged)];
    await submit(); reject();
  }
  let unblock;
  by('file').files = [file(exact,()=>new Promise(resolve=>{unblock=resolve;}))];
  const pending=submit();
  by('viewer').open=false;
  by('viewer').events.toggle();
  unblock(Uint8Array.from(exact).buffer);
  await pending; reject();
  by('viewer').open = true;
  by('file').files = [file(previous)];
  await submit();
  assert(!by('result').hidden && by('regression').hidden && by('comparison').hidden);
  by('file').files = [file(diff)];
  await submit();
  assert(!by('comparison').hidden && by('regression').hidden && by('result').hidden);
  by('file').files = [file(exact)];
  await submit(); assert(success());
  ctx.location.hash='#compose';
  handlers.hashchange({newURL:'http://127.0.0.1/#compose'});
  reject();
  assert.equal(fetches,0);
  console.log('Hub regression viewer: actual native three receipt modes, digest, selection, strict malformation/pack zero-read, stale resets, zero fetch.');
})().catch(err=>{ console.error(err); process.exitCode=1; });
