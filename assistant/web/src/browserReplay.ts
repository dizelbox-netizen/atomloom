import { formulaValueError } from "./formulaJSON";
import { atomKey } from "./formulaEditor";
import type { BrowserFixtures, Data, Example, Plan } from "./loom";
import { sameResult } from "./loomDraft";

type Reply={mode?:string;outputs:Data;checks?:Record<string,boolean>;steps?:string[];delivery?:string};

// Both an unsaved document and a pinned version must prove the same chain
// of observations, the click condition and the final postcondition.
export function validBrowserReplay(result:Reply,plan:Plan,doc:Example["document"],replay:BrowserFixtures["replay"]){
  const {nodes}=plan;
  const {outputs,checks,delivery}=result;
  const verified=doc.outputs?.verified?.ref;
  const steps=new Map(doc.steps.map(s=>[s.id,s]));
  if(result.mode!=="replay" || !checks || Array.isArray(checks) || !replay || !verified?.startsWith("steps.") ||
    !sameResult(result.steps,nodes.map(n=>n.id)) || nodes.length!==steps.size || new Set(result.steps).size!==nodes.length ||
    nodes.some(n=>steps.get(n.id)?.use!==atomKey(n.atom)) ||
    !sameResult(Object.keys(checks).sort(),nodes.filter(n=>n.atom.output==="bool").map(n=>n.id).sort()) ||
    !Object.values(checks).every(v=>typeof v==="boolean") ||
    !Object.entries(replay).every(([id,v])=>typeof v==="string" ?
      nodes.some(n=>n.id===id && n.atom.effect==="read" && n.atom.output==="string") : typeof v==="boolean" && checks[id]===v) ||
    typeof outputs?.verified!=="boolean" || outputs.verified!==checks[verified.slice(6)] ||
    !sameResult(Object.keys(outputs).sort(),Object.keys(plan.outputs).sort()) ||
    !Object.entries(plan.outputs).every(([k,t])=>!formulaValueError(t,outputs[k])))return false;
  const clicks=nodes.filter(n=>n.atom.effect==="external");
  if(!clicks.length)return delivery===undefined;
  const click=clicks[0].id;
  const enabled=steps.get(click)?.with?.enabled?.ref;
  return clicks.length===1 && !!enabled?.startsWith("steps.") && typeof checks[enabled.slice(6)]==="boolean" &&
    delivery===(checks[enabled.slice(6)]?"simulated":"skipped") &&
    Object.entries(doc.outputs??{}).every(([name,port])=>port.ref!=="steps."+click || outputs[name]===delivery);
}
