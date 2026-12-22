import { atomIndex, atomKey, type Catalog, type Step } from "../formulaEditor";
import { operationConflict, operationIndex, type ManagedOperation, type Plan } from "../loom";
const effects = new Map([
  ["pure", "Вычисление"], ["read", "Чтение"], ["write", "Запись"], ["external", "Внешнее действие"],
]);
export const effectLabel=(key:string)=>effects.get(key)??"Неизвестно";
export const knownEffect=(effect?:string)=>effect && effects.has(effect)?effect:"unknown";

// Presentation, example data and the fields of a computed object are never
// evidence of an effect. Include all possible branches, even in a folded row.
export function stepFacts(catalog?:Catalog,plan?:Plan,operations?:ManagedOperation[]){
  const planned=new Map(plan?.nodes?.map(n=>[n.id,n.atom]));
  const atoms=catalog && atomIndex(catalog);
  const {byAtom,ambiguous}=operationIndex(operations);
  return (steps:Step[])=>{
    const keys=new Set<string>(),kinds=new Set<string>(),adapters=new Set<string>();
    for(const step of steps){
      const node=planned.get(step.id);
      for(const [i,key] of [step.use,...Object.values(step.control?.cases??{})].entries()){
        keys.add(key);
        const registered=atoms?.get(key)?.effect;
        const effect=i===0 && node ? (atomKey(node)===key?node.effect??registered:undefined) : registered;
        kinds.add(ambiguous.has(key)?"unknown":knownEffect(effect));
        const handler=byAtom.get(key);
        if(handler)adapters.add(handler.effect);
      }
    }
    const actions=Array.from(kinds).filter(k=>k!=="pure" && k!=="unknown");
    const conflict=Array.from(keys).some(key=>ambiguous.has(key));
    const action=conflict?"Действие не определено":adapters.size?"Адаптер":actions.length?actions.map(effectLabel).join(" / "):undefined;
    const pure=!adapters.size && kinds.size===1 && kinds.has("pure");
    const label=pure?"Только вычисления":Array.from(kinds,k=>k==="unknown"?"Эффект неизвестен":effectLabel(k)).join(" / ");
    return {keys:Array.from(keys),label,pure,action,conflict,adapters:Array.from(adapters,effectLabel),
      effect:kinds.size===1?Array.from(kinds)[0]:undefined};
  };
}

type Facts=ReturnType<ReturnType<typeof stepFacts>>;
export function ContractLine({facts}:{facts:Facts}){
  const {keys,label,adapters}=facts;
  return <span className="block text-xs font-normal text-muted [overflow-wrap:anywhere]">
    {label} · <code title={keys.join(", ")}>{keys.slice(0,2).join(", ")}{keys.length>2 && " и ещё "+(keys.length-2)}</code>
    {facts.conflict && <span className="text-warn"> · {operationConflict}</span>}
    {!!adapters.length && <span className="text-warn"> · Возможное действие исполнителя · {adapters.join(" / ")}</span>}
  </span>;
}

export function AuthorLabel(){
  return <span className="text-xs font-normal text-muted">Подпись автора · </span>;
}

export function PortName({name,caption,kind}:{name:string;caption?:string;kind?:string}){
  return <><code className="break-all">{name}</code>{kind && " · "+kind}{caption && caption!==name &&
    <span className="block text-xs font-normal text-muted [overflow-wrap:anywhere]"><AuthorLabel/>{caption}</span>}</>;
}
