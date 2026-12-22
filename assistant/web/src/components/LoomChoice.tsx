import { useLoom } from "../loom";

export default function LoomChoice({value,onChange}:{value:string;onChange:(value:string)=>void}){
  const {data}=useLoom();
  if (data?.state!=="ready") return null;
  const choices=data.definitions.flatMap(d=>{
    const v=d.versions.find(v=>v.version===d.active);
    if (!v || d.paused || Object.keys(v.inputs).length!==1 || v.inputs.text!=="string") return [];
    return [<option key={d.id} value={d.id+"@"+v.version}>{d.id} v{v.version}{v.hybrid?" · с оценкой ИИ":""}</option>];
  });
  return choices.length ? <label className="text-xs text-muted">Формула <select aria-label="Формула для задачи" className="max-w-full rounded border border-edge bg-panel p-1" value={value} onChange={e=>onChange(e.target.value)}>
    <option value="">Обычная задача</option>{choices}
  </select></label> : null;
}
