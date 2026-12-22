const fs=require("node:fs"),vm=require("node:vm"),assert=require("node:assert/strict");
const js=fs.readFileSync("studio/assets/studio.js","utf8"), a=js.indexOf("function stockPointSVG"), b=js.indexOf("function clearStockSVG",a);
const c=vm.createContext({});
vm.runInContext(js.slice(a,b),c);
const stock=c.stockPointSVG;
const {execFileSync}=require("node:child_process");
const raw = fs.readFileSync("examples/static-observed-price-points/AtomLoom-Observed-Price-Points.svg","utf8");
for(const folder of ["static-observed-price-points","kirov-selected-price-chart"]) {
  const d="examples/"+folder;
  const actual=JSON.parse(execFileSync(process.argv[2],["run-text",d+"/flow.loom","--input",d+"/input.json"],{encoding:"utf8",timeout:10000}));
  assert(stock(actual.svg),folder);
}
assert(stock(raw));
assert(stock(raw.replace(/<title>[^<]+/, "<title>Я &lt;script&gt; &amp; &#34;")));
for(const bad of [
  '<?xml version="1.0"?>'+raw, '<!DOCTYPE svg>'+raw, raw+"\n", raw.replace("<g ","<g onclick=\"x\" "),
  raw.replace("<circle ","<circle href=\"https://example.test\" "),raw.replace('cx="150"', 'cx="&#49;50"'),
  raw.replace("www.w3.org","example.test"), raw.replace("</desc>","<foreignObject/></desc>"),
  raw.replace("</desc>","<!--gone--></desc>"),raw.replace("</title>","&bogus;</title>"),
  raw.replace('font-size="12"', 'font-size="12000"'),raw.replace('cx="150"', 'cx="9999"'),
  raw.replace('</g></svg>',raw.match(/<circle.*?<\/circle>/)[0].repeat(65)+'</g></svg>'),
  "x".repeat(257*1024)
]) assert(!stock(bad));
console.log("Genuine stock SVG both plans; forged tags/attributes/entities/order, bounds: PASS");
