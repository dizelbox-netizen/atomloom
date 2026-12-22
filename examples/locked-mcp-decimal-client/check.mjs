/** Optional official MCP SDK check: exact signed decimal strings over stdio. */
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { isAbsolute, join } from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath, pathToFileURL } from "node:url";

const sdkVersion = "1.32.2";
const version = "2025-11-25";
const formulaPin = "c75f7d0af0be38e4019fc3f79e14dfd8c25dd19e61e9fdc77e22a2e2fb301cfb";
const manifestPin = "3b1e4d4d2be99cf0218bf989bcf5c81d8ef1fdb7ab9fee2d310a7e7a221a1b92";
const lockPin = "64fb0158222863c8ff9569e7927d6b85a9390410cbb9e26ebbb2ee0b4e7ecd19";
const planPin = "2627b8204e14cd03995d8314c7758b9922965b430572d8fa2240e510622fae8b";
const tool = "capacity_violations_decimal";
const route = "/api/violations-decimal";
const max = "9223372036854775807";
const min = "-9223372036854775808";

const asset = (path) => fileURLToPath(new URL(path, import.meta.url));
const sha = (raw) => createHash("sha256").update(raw).digest("hex");
function absolute(value) {
  assert.ok(isAbsolute(value), "Use explicit absolute paths to trusted stock CLI and official SDK");
  return realpathSync(value);
}

async function verify(binary, sdk, cwd) {
  const meta = JSON.parse(readFileSync(join(sdk, "package.json"), "utf8"));
  assert.equal(meta.name,"@modelcontextprotocol/sdk");
  assert.equal(meta.version,sdkVersion);
  const load = (path) => import(pathToFileURL(join(sdk,"dist","esm",path)).href);
  const { Client } = await load("client/index.js");
  const { StdioClientTransport } = await load("client/stdio.js");
  assert.equal((await load("types.js")).LATEST_PROTOCOL_VERSION,version);

  const source = asset("../decimal-capacity-wire/flow.loom");
  const lock = asset("app.lock.json");
  assert.equal(sha(readFileSync(source)),formulaPin);
  assert.equal(sha(readFileSync(lock)),lockPin);
  const native = (...args) => spawnSync(binary,args,{cwd,timeout:5000,maxBuffer:1<<20,encoding:"utf8"});
  const compiled = native("compile-text",source);
  assert.equal(compiled.status,0);
  assert.equal(compiled.stderr,"");
  assert.ok(compiled.stdout.endsWith("\n"));
  // Preserve exact portable bytes, rather than re-encoding formula numbers
  // through JavaScript. The enclosing manifest is checked against its own pin.
  const operation = "demo.capacity.decimal_wire@1.0.0";
  const routes = [{method:"POST",path:route,use:operation,format:"json",output:"rows",
    request_records:{demands:{max_items:64,fields:{end:"string",start:"string",units:"string"}}}}];
  const manifest = '{"schema":2,"name":"capacity-wire-mcp","operations":{"'+operation+'":'
    + compiled.stdout.slice(0,-1) + '},"routes":' + JSON.stringify(routes) + '}\n';
  assert.equal(sha(manifest),manifestPin);
  const app = join(cwd,"app.json");
  writeFileSync(app,manifest,{mode:0o600,flag:"wx"});
  const generated = native("app-lock",app);
  assert.equal(generated.status,0);
  assert.equal(generated.stderr,"");
  assert.equal(generated.stdout,readFileSync(lock,"utf8"));

  const args = ["mcp-stdio-app",app,"--lock",lock,"--lock-sha256",lockPin,
                "--tool",tool,"POST",route,planPin];
  const altered = join(cwd,"changed.json");
  writeFileSync(altered,manifest+"\n",{mode:0o600,flag:"wx"});
  const stale = native(args[0],altered,...args.slice(2));
  assert.equal(stale.status,1);
  assert.equal(stale.stdout,"");
  assert.equal(JSON.parse(stale.stderr).code,"conflict");

  class ObservedStdio extends StdioClientTransport {
    protocol;
    async start() {
      const forward = this.onmessage;
      this.onmessage = (message) => {
        if (message.result?.protocolVersion) this.protocol = message.result.protocolVersion;
        forward?.(message);
      };
      await super.start();
    }
  }
  const transport = new ObservedStdio({command:binary,args,cwd,stderr:"pipe",
                                     env:{PATH:"/usr/bin:/bin",HOME:cwd,TMPDIR:cwd}});
  const client = new Client({name:"decimal-capacity-fixture",version:"1.0.0"},{capabilities:{}});
  const timeout = {timeout:3000};
  const call = (arguments_, name=tool) => client.callTool({name,arguments:arguments_},undefined,timeout);
  let ownedChild, stderrBytes=0;
  transport.stderr.on("data",chunk=>{stderrBytes+=chunk.length;});
  try {
    await client.connect(transport,timeout);
    ownedChild=transport._process; // Version-specific observation for clean-exit proof only.
    assert.ok(ownedChild && ownedChild.pid === transport.pid);
    assert.equal(transport.protocol,version);
    const listed=await client.listTools(undefined,timeout);
    assert.deepEqual(listed.tools.map(entry=>entry.name),[tool]);
    const props=listed.tools[0].inputSchema.properties;
    const str={type:"string"};
    assert.deepEqual(props.capacity,str);
    assert.deepEqual(props.demands,{type:"array",maxItems:64,items:{type:"object",
      required:["end","start","units"],additionalProperties:false,properties:{end:str,start:str,units:str}}});
    const normal={window:{start:"0",end:"8"},capacity:"9223372036854775806",demands:[
      {start:"0",end:"4",units:max},{start:"4",end:"8",units:max}]};
    const last="-9223372036854775807";
    const negative={window:{start:min,end:last},capacity:"0",demands:[{start:min,end:last,units:max}]};
    async function expect(body,row) {
      const result=await call(body);
      assert.equal(result.isError ?? false,false);
      assert.deepEqual(result.structuredContent,{rows:[row]});
      assert.equal(result.content.length,1);
      assert.equal(result.content[0].type,"text");
      assert.deepEqual(JSON.parse(result.content[0].text),result.structuredContent);
    }
    await expect(normal,{start:"0",end:"8",demand:max,capacity:"9223372036854775806",excess:"1"});
    await expect(negative,{start:min,end:last,demand:max,capacity:"0",excess:max});
    await assert.rejects(call(normal,"not_reviewed"),error=>error.code===-32602);
    for(const [body,code] of [
      [{...normal,capacity:1},"invalid_input"],
      [{...normal,capacity:"-0"},"invalid_input"],
      [{...normal,capacity:"9223372036854775808"},"invalid_input"],
      [{...normal,demands:[{...normal.demands[0],extra:"1"}]},"invalid_input"],
    ]) {
      assert.deepEqual(await call(body),{content:[{type:"text",text:code}],isError:true});
    }
  } finally {
    await client.close();
  }
  assert.equal(transport.pid,null);
  assert.equal(ownedChild.exitCode,0);
  assert.equal(ownedChild.signalCode,null);
  assert.equal(stderrBytes,0);
  console.log(`Official MCP SDK ${sdkVersion} / ${version}: exact signed decimal strings in structuredContent, strict refusals and clean exit.`);
}

if(process.argv.length!==4){
  console.error("usage: node check.mjs /absolute/trusted/atomloom /absolute/node_modules/@modelcontextprotocol/sdk");
  process.exitCode=2;
}else{
  const [binary,sdk]=process.argv.slice(2).map(absolute);
  const cwd=mkdtempSync(join(tmpdir(),"atomloom-mcp-decimal-"));
  try { await verify(binary,sdk,cwd); }
  finally { rmSync(cwd,{recursive:true,force:true}); }
}
