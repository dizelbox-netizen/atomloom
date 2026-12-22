import { loomApi } from "./api";
import type { Draft } from "./formulaEditor";
import { message, type BrowserFixtures, type Data, type Definition, type HTTPFixtures } from "./loom";
import { sameResult, verifiedRevision } from "./loomDraft";

export type FormulaBase={name:string;rev:number;purpose:string};
type Fixtures={http:HTTPFixtures;browser?:never}|{browser:BrowserFixtures;http?:never};

// Retrying after a lost response must identify the same document and test data.
export async function saveFormulaVersion(data:Draft,fixtures:Fixtures,result:{hash:string;outputs:Data},id:string,base?:FormulaBase){
  const name=data.document.name;
  const expected=Object.keys(data.expected).length ? data.expected : result.outputs;
  const response=await loomApi<Definition>("/draft",{
    document:data.document,sample:data.sample,presentation:data.presentation??{},expected,...fixtures,
    rev:base?.name===name ? base.rev : 0,purpose:base?.purpose??"",save_id:id,
  });
  const items=response.versions.filter(v=>v.save_id===id);
  const item=items[0];
  if(response.id!==name || items.length!==1 || response.versions[item.version-1]!==item ||
    item.plan?.hash!==result.hash || !sameResult(item.http,fixtures.http) || !sameResult(item.browser,fixtures.browser) ||
    !sameResult(item.document,data.document) || !sameResult(item.sample,data.sample) ||
    !sameResult(item.presentation??{},data.presentation??{}) || !sameResult(item.expected,expected))
    throw new SyntaxError("Сервер не подтвердил состав версии. Проверьте запись в библиотеке.");
  const definition=item.status==="draft" ? verifiedRevision(response,await loomApi<Definition>("/version",{
    name,version:item.version,rev:response.rev,action:"test",
  }),item.version,"test") : response;
  const tested=definition.versions[item.version-1];
  if(definition.id!==name || tested?.save_id!==id || tested.plan.hash!==result.hash ||
    !["tested","approved","published"].includes(tested.status))throw new SyntaxError("Проверка версии не подтверждена.");
  return {definition,version:item.version};
}

export function saveVersionError(e:unknown){
  return e instanceof SyntaxError ? e.message : String(e).includes("stale") ?
    "Формула с таким именем уже есть или изменилась. Откройте её из библиотеки или задайте новое имя." : message(e);
}
