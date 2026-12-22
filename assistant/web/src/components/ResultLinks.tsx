import {useState} from "react";
import type {Example} from "../loom";

type Document = Example["document"];
type Edge = {source:string; port:string};

// Follow data references only. depends_on imposes order, but carries no value.
// A diamond has one destination with two inputs, not two copies of the subtree.
export function consumers(doc:Document, roots:string[]){
  const next=new Map<string,string[]>(), incoming=new Map<string,Edge[]>();
  const nodes=new Map(doc.steps.map((step,i)=>[step.id,{step,number:i+1}]));
  for(const step of doc.steps){
    const edges:Edge[]=[];
    for(const [port,link] of Object.entries(step.with??{})){
      if(typeof link.ref!=="string" || !link.ref.startsWith("steps."))continue;
      const source=link.ref.slice(6);
      edges.push({source,port});
      if(!next.has(source))next.set(source,[]);
      next.get(source)!.push(step.id);
    }
    incoming.set(step.id,edges);
  }
  const reached=new Set(roots.filter(id=>nodes.has(id)));
  const queue=Array.from(reached), start=queue.length;
  for(let i=0;i<queue.length;i++){
    for(const id of next.get(queue[i])??[]){
      if(!reached.has(id)){reached.add(id);queue.push(id);}
    }
  }
  const rows=queue.slice(start).map(id=>({
    ...nodes.get(id)!,
    edges:incoming.get(id)!.filter(e=>reached.has(e.source)).map(e=>({...e,from:nodes.get(e.source)!.number})),
  }));
  const outputs=Object.entries(doc.outputs??{}).flatMap(([name,link])=>{
    if(typeof link.ref!=="string" || !link.ref.startsWith("steps."))return [];
    const id=link.ref.slice(6);
    return reached.has(id)?[{name,id,from:nodes.get(id)!.number}]:[];
  });
  return {rows,outputs};
}

type Props=Pick<Example,"document"|"presentation"> & {
  roots:string[]; href?:(id:string)=>string; select?:(id:string)=>void;
};
export function Links({document:doc,presentation,roots,href,select}:Props){
  const {rows,outputs}=consumers(doc,roots);
  const jump=(id:string,caption:string)=>href?
    <a className="text-accent-2" href={href(id)}>{caption} ↗</a>:
    <button type="button" className="text-left text-accent-2" onClick={()=>select?.(id)}>{caption} →</button>;
  if(!rows.length && !outputs.length)return <p>Другие шаги и выходы формулы не ссылаются на эти результаты.</p>;
  return <div className="space-y-2 py-1 [overflow-wrap:anywhere]">
    <p className="text-muted">Это связи в формуле. По ним нельзя определить, какая ветвь сработала при запуске.</p>
    {outputs.length ? <div>{outputs.map(({name,id,from})=><p key={name}>
      <b>Выход формулы · <code>{name}</code></b> ← {jump(id,"Шаг "+from)}
    </p>)}</div>:<p>Связи с выходами формулы нет.</p>}
    {!!rows.length && <ol className="divide-y divide-edge">
      {rows.map(({step,number,edges})=><li key={step.id} className="py-1">
        {jump(step.id,"Шаг "+number+" · "+(presentation?.steps?.[step.id]?.title||step.id))}
        <div className="flex flex-wrap gap-x-3 text-muted">
          <code>{step.use}</code>
          {edges.map(({port,from})=><span key={port}>Шаг {from} → <code>{port}</code></span>)}
        </div>
      </li>)}
    </ol>}
  </div>;
}

export default function ResultLinks(props:Props){
  const [open,show]=useState(false);
  return <details onToggle={e=>show(e.currentTarget.open)}>
    <summary className="cursor-pointer text-accent-2">Куда передаётся результат</summary>
    {open && <Links {...props}/>}
  </details>;
}
