import { useState } from "react";
import { operationConflict, operationIndex, type ManagedOperation } from "../loom";
import { atomIndex, kinds, operatorNames, type Catalog, type Draft, type Step } from "../formulaEditor";
import { effectLabel, knownEffect } from "./StepFacts";

// The declared ports belong to the atom. A surrounding operator can
// change the shape of the step result (for example, map returns a list).
export function StepContract({step,catalog}:{step:Step;catalog?:Catalog}){
  if(!catalog)return null;
  const op=step.control?.op??"call";
  const operator=catalog.operators.find(item=>item.name===op);
  const controls=operatorNames[op]??operator?.summary??op;
  const entries=[["",step.use],...Object.entries(step.control?.cases??{})];
  return <div role="group" aria-label={"Контракт шага "+step.id}
    className="space-y-1 rounded-lg border border-edge p-2 text-xs leading-relaxed [overflow-wrap:anywhere]">
    {entries.map(([branch,key])=>{
      const atoms=atomIndex(catalog),atom=atoms.get(key);
      const tag=branch?"Ветка «"+branch+"» · ":"";
      if(!atom && atoms.has(key))return <p key={branch} className="text-warn">{tag}<code>{key}</code> · В каталоге несколько записей этой версии</p>;
      if(!atom)return <p key={branch} className="text-warn">{tag}<code>{key}</code> · Нет такой версии в каталоге</p>;
      const inputs=Object.entries(atom.inputs??{});
      return <div key={branch}>
        <p>{tag}По каталогу · {effectLabel(atom.effect)} · <code>{key}</code>
          {!branch && <> · {controls}</>}</p>
        <p className="text-muted">{inputs.length?"Входы атома · ":"Без входов"}
          {inputs.map(([port,kind],i)=><span key={port}>{i>0 && ", "}<code>{port}</code> ({kinds[kind]??kind})</span>)}
          {" → "}{kinds[atom.output]??atom.output}</p>
      </div>;
    })}
  </div>;
}

function browserInstruction(op:string,step:Step,sample?:Draft["sample"]){
  const ports=step.with;
  function source(key:string){
    const ref=ports?.[key]?.ref;
    if(ref?.startsWith("inputs."))return "из поля «"+ref.slice(7)+"»";
    if(ref?.startsWith("steps."))return "из шага «"+ref.slice(6)+"»";
  }
  function argument(key:string){
    const value=ports?.[key]?.value;
    return source(key)??(typeof value==="string"?"«"+value+"»":"не задан");
  }
  const ref=ports?.text?.ref;
  const example=ref?.startsWith("inputs.") && sample?.[ref.slice(7)];
  const sampleLabel=typeof example==="string"?" · в примере «"+example+"»":"";
  const button=source("text")?"кнопку с названием "+source("text"):"кнопку "+argument("text");
  const selector=" · селектор "+argument("selector");
  const gate=ports?.enabled?.ref;
  const condition=gate?.startsWith("steps.")?"если шаг «"+gate.slice(6)+"» вернул «Да»":
    gate?.startsWith("inputs.")?"если в поле «"+gate.slice(7)+"» выбрано «Да»":"условие нажатия не задано";
  switch(op){
    case "open":return "Открыть страницу по ссылке "+argument("url");
    case "button":return "Проверить доступность кнопки "+(source("text")?"с названием ":"")+argument("text")+sampleLabel+selector;
    case "click":return "Нажать "+button+", "+condition+sampleLabel+selector;
    case "matches":return "Сверить текст на странице со значением "+argument("text")+sampleLabel+selector;
    case "get":return "Прочитать ответ GET по адресу "+argument("url");
  }
}

// Only the document and the exact registered versions may describe an action.
// A title, example, object field or connector name says nothing about effects.
export default function FormulaEffects({ draft, catalog, reveal, operations, hasExecutor, browser }: {
  draft?: Pick<Draft,"document"> & Partial<Pick<Draft,"sample">>; catalog?: Catalog; operations?: ManagedOperation[]; reveal?: (id: string) => void; hasExecutor?:boolean;
  browser?:Record<string,string>;
}) {
  const [expanded, expand] = useState(false);
  if (!draft) return <p className="text-xs text-warn">Исправьте исходный код, чтобы увидеть состав формулы.</p>;
  const { steps, outputs } = draft.document;
  if (!steps.length) return null;
  if (!catalog) return <p className="text-xs text-muted">Без каталога нельзя определить действия атомов.</p>;
  const atoms = atomIndex(catalog);
  const {byAtom, ambiguous} = operationIndex(operations);
  const rows = steps.flatMap((step, i) => [
    ["", step.use], ...Object.entries(step.control?.cases ?? {}),
  ].map(([branch, key]) => {
    const atom = atoms.get(key);
    const effect = ambiguous.has(key) ? "unknown" : knownEffect(atom?.effect);
    return { step, n: i + 1, branch, key, effect, handler: byAtom.get(key) };
  }));
  const actions = rows.filter(r => r.effect !== "pure" || !!r.handler);
  const unknown = actions.some(r => r.effect === "unknown");
  return <section className="min-w-0 rounded-lg border border-edge p-3 text-xs leading-relaxed [overflow-wrap:anywhere]"
    aria-label="По открытой формуле">
    <div className="flex flex-wrap items-center justify-between gap-1">
      <strong>По открытой формуле</strong>
      <span className="text-muted">Шагов · {steps.length}</span>
    </div>
    {unknown ? <p className="text-warn">Не все действия определены. Проверьте версии атомов в каталоге.</p>
      : !actions.length && hasExecutor ? <p>Атомы только вычисляют значения. Запросы к внешним системам обрабатывает исполнитель скила.</p>
      : !actions.length ? <p>Только вычисления. Внешних вызовов в формуле нет. Отдельный исполнитель может использовать её результат. Фактические действия видны в журнале, если исполнитель их записал.</p>
      : <p>Возможные действия по каталогу атомов</p>}
    {actions.map(({step, n, branch, key, effect, handler}) => {
      const label = "Шаг " + n + (branch ? " · ветка " + branch : "");
      return <div key={n + "/" + branch} className="border-t border-edge py-1">
        <div className="flex flex-wrap items-center gap-x-2">
          {reveal && !branch && effect !== "unknown" ?
            <button type="button" className="text-accent-2" onClick={() => reveal(step.id)}>{label} ↓</button> :
            <span className="text-muted">{label}</span>}
          <span className={effect === "external" || effect === "write" ? "text-warn" : undefined}>
            {effectLabel(effect)}
          </span>
          <code>{key}</code>
          {ambiguous.has(key) && <span className="text-warn">{operationConflict}</span>}
          {handler && <span className="text-warn">Возможное действие исполнителя · {effectLabel(handler.effect)}</span>}
        </div>
        {effect !== "unknown" && !branch && browser && Object.hasOwn(browser,key) &&
          <p className="font-medium">{browserInstruction(browser[key],step,draft.sample)}</p>}
        {effect !== "unknown" && <div className="flex flex-wrap gap-x-3 text-muted">
          {Object.entries(step.with ?? {}).map(([port, link]) =>
            <code key={port}>{port} ← {link.ref ?? "Константа"}</code>)}
          {step.depends_on?.length ? <span>После · {step.depends_on.join(", ")}</span> : null}
        </div>}
      </div>;
    })}
    <details open={expanded} onToggle={event => expand(event.currentTarget.open)}>
      <summary className="cursor-pointer text-accent-2">Атомы и выходы</summary>
      {expanded && rows.map(r => <div key={r.n + "/" + r.branch}>
        {r.n}{r.branch && " · " + r.branch} · <code>{r.key}</code> · {effectLabel(r.effect)}
      </div>)}
      {expanded && <div className="mt-1 border-t border-edge pt-1">
        {Object.entries(outputs).map(([key, link]) => <div key={key}>
          <code>{typeof link.ref === "string" ? link.ref : "Константа"} → {key}</code>
        </div>)}
      </div>}
    </details>
  </section>;
}
