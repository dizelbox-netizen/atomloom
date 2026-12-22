const fs=require("node:fs"),vm=require("node:vm"),assert=require("node:assert/strict");
const asset=fs.readFileSync(process.argv[2],"utf8"), part=(a,b)=>{
  const i=asset.indexOf(a),j=asset.indexOf(b,i);assert(i>=0&&j>i);return asset.slice(i,j);
};
class Tag { constructor(tag){this.tag=tag;this.children=[];this.open=false;this.isConnected=true;} append(...items){this.children.push(...items);} }
const key="local.review@2.0.0", src="source-must-not-export", sample="sample-must-not-export", hidden="graph-literal-must-not-export";
const data={section:key,hash:"c".repeat(64),sections:["",key],definition_draft:{entry_plan_sha256:"a".repeat(64),source_sha256:"b".repeat(64)},
  graph:{inputs:{request:"records",amount:"int64"},outputs:{accepted:"bool"},steps:[{literal:hidden}]}};
const downloads=[], nav={value:key}, parent={open:true};
const c={document:{createElement:x=>new Tag(x)},kirovMode:false,formula:{value:src},inputs:{value:sample},data,src,
  isReceiptPin:x=>typeof x==="string"&&/^[a-f0-9]{64}$/.test(x),el:x=>x==="compose-tools"?parent:nav,
  revision:1,visualTicket:2,visualTransformEpoch:3,location:{hash:"#compose"},visualData:data,
  visualButton:(label,click)=>({label,click}),downloadBinaryPreview:(...a)=>downloads.push(a),
  fetch:()=>assert.fail("network request")};
vm.createContext(c);
vm.runInContext(asset.match(/^const STARTER_KINDS = .*;$/m)[0]+part("function galleryFields(","function galleryText(")+
  part("function isPortMap(","async function authoring(")+part("function definitionImportKey(","function reviewedDefinitionSections(")+
  part("let clearNamedDefinitionContract =","function visualLocalCallSwitch("),c);
const evaluate=x=>vm.runInContext(x,c);
assert(asset.includes("const ports = visualNamedDefinitionContract(data,describedSource);"));
assert.equal(evaluate('visualNamedDefinitionContract({...data,section:""},src)'),null);
assert.equal(evaluate('visualNamedDefinitionContract({...data,definition_draft:null},src)'),null);
assert.equal(evaluate('visualNamedDefinitionContract({...data,graph:{inputs:{request:"URL"},outputs:{}}},src)'),null);
assert.equal(evaluate('visualNamedDefinitionContract({...data,graph:{inputs:{["request\\n"]:"string"},outputs:{}}},src)'),null);
assert(evaluate('visualNamedDefinitionContract({...data,graph:{inputs:null,outputs:{}}},src)'));
const panel=evaluate("visualNamedDefinitionContract(data,src)"), [summary,,list,download]=panel.children;
assert.match(summary.textContent,/Контракт подформулы/);
assert.deepEqual(list.children.map(x=>x.textContent),["Входы","amount · int64, request · records","Выходы","accepted · bool"]);
download.click(); assert.equal(downloads.length,0);
panel.open=true; assert.equal(downloads.length,0); download.click();
assert.equal(downloads.length,1);
const [bytes,type,file]=downloads[0];
assert.equal(file,"atomloom-named-port-contract.json");assert.equal(type,"application/json;charset=utf-8");
assert.deepEqual(JSON.parse(bytes),{format:"atomloom.named-port-contract",version:1,operation:key,
  bundle_sha256:"b".repeat(64),entry_plan_sha256:"a".repeat(64),definition_plan_sha256:"c".repeat(64),
  inputs:{amount:"int64",request:"records"},outputs:{accepted:"bool"}});
assert(![src,sample,hidden].some(s=>bytes.includes(s)));
parent.open=false;download.click();parent.open=true;
nav.value="";download.click();nav.value=key;
c.revision++;download.click();c.revision--;
c.visualTransformEpoch++;download.click();c.visualTransformEpoch--;
c.formula.value="edited";download.click();c.formula.value=src;
evaluate("clearNamedDefinitionContract()");panel.open=true;download.click();
assert.equal(downloads.length,1);
console.log("PASS named port-only explicit download, no source/sample/graph, empty/malformed and stale guards, zero network");
