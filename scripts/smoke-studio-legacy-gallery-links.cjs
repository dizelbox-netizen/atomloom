const fs=require("node:fs"),vm=require("node:vm"),assert=require("node:assert/strict");
const js=fs.readFileSync(process.argv[2],"utf8");
const cut=(a,b)=>{const start=js.indexOf(a),end=js.indexOf(b,start+1);assert(start>=0&&end>start);return js.slice(start,end);};
const ctx=vm.createContext({
  available:[],BUILTIN_EXAMPLES:new Map(),CURATED_EXAMPLE_NOTES:new Map([["kirov-two-card-replay",{}]]),
  links:[],location:{hash:"#houses"}, pagedManagedGallery:()=>true,managedGalleryID:()=>true,
});
const alias=cut("  const exampleHashes =","  function route()");
const managed=cut("  function managedLink()","  const managedPaging =");
const hit=()=>vm.runInContext("(() => {"+alias+managed+"return [exampleHashes.get(location.hash),managedLink()];})()",ctx);
assert.deepEqual(Array.from(hit()),[undefined,""]);
ctx.location.hash="#houses-prepared";
assert.deepEqual(Array.from(hit()),[undefined,""]);
ctx.location.hash="#kirov-two-card-replay";
assert.deepEqual(Array.from(hit()),[undefined,""]);
ctx.location.hash="#synthetic-record-count";
assert.deepEqual(Array.from(hit()),[undefined,"synthetic-record-count"]);
ctx.location.hash="#houses";
ctx.BUILTIN_EXAMPLES.set("house-polygon-registry",{});
assert.deepEqual(Array.from(hit()),["house-polygon-registry",""]);
ctx.location.hash="#houses-prepared";
ctx.BUILTIN_EXAMPLES.set("house-kirov-prepared",{});
assert.deepEqual(Array.from(hit()),["house-kirov-prepared",""]);
console.log("Legacy gallery hashes: absent aliases refused, managed and default aliases preserved.");
