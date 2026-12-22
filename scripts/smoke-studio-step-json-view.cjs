const assert=require("node:assert/strict"), fs=require("node:fs"), vm=require("node:vm");
const js=fs.readFileSync(process.argv[2],"utf8"), html=fs.readFileSync(process.argv[3],"utf8");
assert(html.includes('id="studio-step-detail-json-view" hidden'));
const slice=(a,b)=>{const first=js.indexOf(a),last=js.indexOf(b,first+1);assert(first>=0&&last>first);return js.slice(first,last);};
const elements=new Map(),el=id=>{
  if(!elements.has(id))elements.set(id,{hidden:true,textContent:"",addEventListener(_,listener){this.click=listener;}});
  return elements.get(id);
};
const box=vm.createContext({Blob,el,stepDetailStatus:el("status")});
const run=code=>vm.runInContext(code,box);
run([slice("function readableStepJSON","function nestedDetailPayload"),
     slice("const showRootStepJSON","function showStepDetailPicker"),
     slice("function renderStepDetail","function clearPreviewStepValues")].join("\n"));
const args='{"max":9223372036854775807,"deep":["a  b","\\u0020","\\\"}]",-0,1e+02]}';
const value='{"min":-9223372036854775808}';
const expected='{\n  "max": 9223372036854775807,\n  "deep": [\n    "a  b",\n    "\\u0020",\n    "\\\"}]",\n    -0,\n    1e+02\n  ]\n}';
const button=el("studio-step-detail-json-view"), pre=el("studio-step-detail-args"), result=el("studio-step-detail-result");
box.reply={step_detail:{id:"exact",args:{status:"shown",json:args},result:{status:"shown",json:value}}};
run('renderStepDetail(reply,"exact")');
assert.equal(pre.textContent,args);
assert.equal(result.textContent,value);
button.click();
assert.equal(pre.textContent,expected);
assert.equal(result.textContent,'{\n  "min": -9223372036854775808\n}');
button.click();
assert.equal(pre.textContent,args);
button.click();
run("clearStepDetail()");
assert.equal(button.hidden,true);
assert.equal(pre.textContent,"");
assert.equal(result.textContent,"");
for(const json of ['1e+02','[]','['.repeat(17)+'0'+']'.repeat(17),'['.repeat(8)+'0,'.repeat(1990)+'0'+']'.repeat(8)]) {
  box.reply={step_detail:{id:"exact",args:{status:"shown",json},result:{status:"too_large"}}};
  run('renderStepDetail(reply,"exact")');
  assert.equal(button.hidden,true);
  assert.equal(pre.textContent,json);
  assert.match(result.textContent,/4 КиБ/);
}
console.log("Root step view: exact lexical JSON, caps, status, and local reset PASS.");
