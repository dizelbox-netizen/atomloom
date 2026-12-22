import { stepProperty } from "../formulaNavigation";
import { useRef, type ReactNode } from "react";
import type { Step } from "../formulaEditor";
import { field, operationConflict, operationIndex, type ManagedOperation } from "../loom";

export function operationKeywords(op?:ManagedOperation){
  if(!op)return "";
  return [op.atom,op.action,op.effect].join(" ");
}

export default function OperationDetails({operation:op}:{operation:ManagedOperation}){
  return <div role="group" aria-label={"Как работает "+op.atom}
    className="min-w-0 rounded-lg border border-edge bg-panel p-3 text-xs leading-relaxed space-y-2 [overflow-wrap:anywhere]">
    <div className="flex items-center gap-x-2 flex-wrap">
      <strong>Подключение ассистента</strong>
      {op.effect==="read" && <span className="text-accent-2">Только чтение</span>}
      {op.effect==="external" && <span className="text-warn">Может изменить внешние данные</span>}
      {op.effect==="write" && <span className="text-warn">Может изменить данные ассистента</span>}
    </div>
    {op.action!==op.atom.split("@")[0] && <p>Действие · <code>{op.action}</code></p>}
    <p>Здесь показаны возможности адаптера. Условия вызова и аргументы задаёт шаг формулы.</p>
  </div>;
}

// Match exact versions in the current document. One adapter may be used
// by several steps with different inputs and captions.
export function SourceWithOperations({steps,operations,selected,select,source,children}:{
  steps:Step[];operations?:ManagedOperation[];selected?:string;select:(id:string)=>void;source:string;children:ReactNode;
}){
  const pane=useRef<HTMLDivElement>(null);
  const {byAtom,ambiguous}=operationIndex(operations);
  const options=steps.flatMap((step,i)=>{
    const operation=byAtom.get(step.use);
    return operation || ambiguous.has(step.use)?[{id:step.id,number:i+1,atom:step.use,operation}]:[];
  });
  const current=options.find(o=>o.id===selected)??options[0];
  const marker=current && stepProperty(source,current.id,"id");
  function showLine(){
    const el=pane.current?.querySelector<HTMLElement>("textarea, pre");
    if(!el || !marker)return;
    el.focus({preventScroll:true});
    if(el instanceof HTMLTextAreaElement){
      el.setSelectionRange(marker.start,marker.end);
    }else if(el.firstChild instanceof Text){
      const selection=window.getSelection();
      const range=document.createRange();
      range.setStart(el.firstChild,marker.start);
      range.setEnd(el.firstChild,marker.end);
      selection?.removeAllRanges();
      selection?.addRange(range);
    }
    const lineHeight=parseFloat(getComputedStyle(el).lineHeight);
    if(lineHeight)el.scrollTop=Math.max(0,marker.line-3)*lineHeight;
    el.scrollIntoView?.({block:"nearest"});
  }
  // Keep the textarea mounted while the JSON is temporarily incomplete.
  return <div className={current?"grid gap-3 grid-cols-[repeat(auto-fit,minmax(min(100%,21rem),1fr))]":undefined}>
    <div ref={pane} className="min-w-0">{children}</div>
    {current && <aside className="min-w-0 space-y-2" aria-label="Подключения в исходном коде">
      <label className="block font-medium">Действия ассистента в формуле
        <select aria-label="Разобрать действие шага" className={field+" mt-1 font-normal"}
          value={current.id} onChange={e=>select(e.target.value)}>
          {options.map(({id,number,atom})=>
            <option value={id} key={id}>Шаг {number} · {atom} · {id}</option>)}
        </select>
      </label>
      <div className="flex flex-wrap items-center gap-2">
        <code className="text-muted break-all">{current.atom}</code>
        {marker && <button type="button" className="text-accent-2" onClick={showLine}
          aria-label={"Показать шаг "+current.id+" в коде"}>Строка {marker.line} ↗</button>}
      </div>
      {current.operation?<OperationDetails operation={current.operation}/>:<p className="text-warn">{operationConflict}</p>}
    </aside>}
  </div>;
}
