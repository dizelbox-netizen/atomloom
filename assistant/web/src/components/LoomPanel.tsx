import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { btn, currentExecutor, hostStatus, useLoom, type Overview } from "../loom";
import { readDraft, readRun } from "../loomDraft";
import FormulaWorkspace, { type WorkspaceProps } from "./FormulaWorkspace";
import FormulaView from "./FormulaView";

type Props=Omit<WorkspaceProps,"data"|"skill"> & {target?:HTMLElement|null;selectedSkill?:string;inline?:boolean;overview?:boolean;onInboxSkills?:(names:string[])=>void};
export default function LoomPanel({target,selectedSkill,inline,overview,onInboxSkills,...args}:Props){
  const {data:loaded,error,reload}=useLoom();
  useEffect(()=>{
    if(loaded?.bindings)onInboxSkills?.(loaded.bindings.filter(binding=>binding.inbox_link).map(binding=>binding.skill));
  },[loaded,onInboxSkills]);
  const dialog=useRef<HTMLDialogElement>(null);
  const [opened,show]=useState(false);
  const inCard=(content:React.ReactNode)=>target && selectedSkill?createPortal(content,target):null;
  const offline:Overview={state:"offline",definitions:[],runs:[],bindings:[],model:false};
  const data=loaded?(error?{...loaded,state:"offline"}:loaded):
    error && (readDraft() || readRun() || selectedSkill && (readDraft(selectedSkill) || readRun(selectedSkill)))?offline:undefined;
  if(!data)return inCard(error?<p role="alert">{error} <button onClick={reload}>Повторить</button></p>:
    <p className="text-xs text-muted">Загружаю формулу…</p>);
  if(data.state==="disabled")return inCard(<>
    <p className="text-xs text-muted">Сервис AtomLoom отключён.</p>
    <FormulaView key={selectedSkill} skill={selectedSkill} offline/>
  </>);
  const selected=data.bindings?.find(b=>b.skill===selectedSkill);
  const definition=data.definitions.find(d=>d.id===selected?.name);
  return <>
    <button className={btn} onClick={()=>{reload();show(true);dialog.current?.showModal();}}>Формулы · {data.state==="offline"?"без связи":data.definitions.length}</button>
    {inCard(inline?<FormulaWorkspace key={selectedSkill} {...args} skill={selectedSkill} data={data}/>:
      <div className="space-y-2 text-xs">
        <div className="overview-line">
        <b className="mr-auto">{selected?"Формула · "+selected.name+" v"+selected.version:"Формула не подключена"}</b>
        <button className={btn+" text-accent-2"} onClick={()=>args.navigate?.("formula")}>
          {selected?"Посмотреть и изменить формулу":"Подключить формулу"}</button>
        </div>
        {data.state!=="ready" && <p className="text-warn">{hostStatus(data.state)}</p>}
        {selected && (definition?.paused || definition?.active!==selected.version) && <p className="text-warn">
          {definition?.paused?"Формула на паузе.":"Подключённая версия неактивна."}
        </p>}
        {overview && selected && <FormulaView key={[selectedSkill,selected.rev,definition?.rev].join("-")}
          skill={selectedSkill} compact required executor={currentExecutor(data,selectedSkill)} pin={{formula:selected.name,version:selected.version,hash:selected.hash}}/>}
      </div>)}
    {createPortal(<dialog ref={dialog} aria-label="Формулы" onClose={()=>show(false)}
      onKeyDown={e=>{if(e.key==="Escape")e.stopPropagation();}}
      className="m-auto max-h-[92dvh] w-[min(960px,95vw)] overflow-auto rounded-xl border border-edge bg-panel p-4 text-sm text-text backdrop:bg-black/40">
      <div className="flex items-center justify-between mb-3"><b>Формулы AtomLoom</b>
        <button className={btn} onClick={()=>dialog.current?.close()}>Закрыть</button></div>
      {opened && <FormulaWorkspace tasks={args.tasks} skills={args.skills} data={data}/>}
    </dialog>,document.body)}
    {error && <p role="alert">{error}</p>}
  </>;
}
