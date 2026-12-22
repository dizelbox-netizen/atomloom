import { memo, useId, type CSSProperties } from "react";
import LabWave from "./LabWave";
import "./RobotLab.css";

export const roles = {
  scan: "Чтение и поиск", compute: "Анализ", build: "Команды и изменения", check: "Проверки и итоги",
};
export type Role = keyof typeof roles;

function Gear({small=false}: {small?:boolean}) {
  const teeth = small ? 8 : 12;
  return <g transform={small ? "translate(94 28) scale(.67)" : "translate(77 38)"}>
    <g className={small ? "lab-pinion" : "lab-gear"}>
      {Array.from({length:teeth},(_,i) =>
        <path key={i} transform={"rotate("+i*360/teeth+")"} d="M-2-9 -1.6-13H1.6L2-9" fill="currentColor"/>)}
      <circle r="10.5" fill="#302038" stroke="currentColor" strokeWidth="2"/>
      <path d="M0-10V10M-8.66-5 8.66 5M-8.66 5 8.66-5" stroke="currentColor" strokeWidth="2.5"/>
      <circle r="4.5" fill="#ffe0a6"/><circle r="2.2" fill="#614257"/>
      <path d="M-9-5Q-6-11 1-10" stroke="white" strokeWidth="1.6"/>
    </g>
  </g>;
}

function Joint({r}: {r:number}) {
  return <g>
    <circle r={r} fill="#182539" stroke="#aac5dd" strokeWidth="1.1"/>
    <circle r={r-1.7} stroke="currentColor" strokeWidth="1.2" strokeDasharray="1.6 1.1"/>
    <circle r={r*.4} fill="#071321" stroke="#71899e" strokeWidth=".9"/>
    <path d="M-1.4 0h2.8" stroke="currentColor" strokeWidth="1.5"/>
  </g>;
}

const Robot = memo(function Robot({role}: {role: Role}) {
  const id = useId().replace(/:/g, "");
  const metal = "url(#" + id + "metal)";
  const dots = "url(#" + id + "dots)";
  const flip = role === "check" || role === "build";
  return <svg className={"lab-bot lab-" + role} data-tool={role} viewBox="0 0 68 64" fill="none" aria-hidden="true">
    <defs>
      <linearGradient id={id+"metal"} x2="0" y2="1">
        <stop stopColor="#d0e1ed"/><stop offset=".28" stopColor="#72869e"/>
        <stop offset=".33" stopColor="#354962"/><stop offset="1" stopColor="#172238"/>
      </linearGradient>
      <pattern id={id+"dots"} width="3" height="3" patternUnits="userSpaceOnUse">
        <circle cx="1.5" cy="1.5" r=".94" fill="currentColor"/>
      </pattern>
    </defs>
    <g transform={flip ? "translate(68 0) scale(-1 1)" : undefined}>
      <ellipse cx="22" cy="59" rx="25" ry="3" fill="currentColor" opacity=".18"/>
      <path d="M2 58v-4l8-4 4-9h13l5 9 9 4v4Z" fill={metal} stroke="#9caec3"/>
      <path d="M5 56h31" stroke="currentColor" strokeWidth="2" strokeDasharray="3 1"/>
      <g className="lab-tools">
        {role==="build" && <>
          <Gear/><Gear small/>
          <path className="lab-sparks" d="M67 23l-5-6m10 3-1-8m6 8 4-6" stroke="#ffe9a6" strokeWidth="2" strokeLinecap="round"/>
        </>}
        {role==="scan" && <>
          <path d="M71 30h12l5 5v20H71Z" fill="#0b3155" stroke="currentColor" strokeWidth="1.5"/>
          <path d="M74 35h7m-7 4h11m-11 4h8m-8 4h10m-10 4h6" stroke="#9beaff" strokeWidth="1.5"/>
          <path className="lab-laser" fill="currentColor" opacity=".6"/>
        </>}
        {role==="check" && <>
          <path d="M59 44h23l6 7H64Z" fill="#164556" stroke="currentColor" strokeWidth="2"/>
          <g className="lab-tick">
            <circle cx="86" cy="26" r="9" fill="#063f3f" stroke="currentColor" strokeWidth="1.5"/>
            <path d="m81 26 4 4 7-8" stroke="#8fffe0" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round"/>
          </g>
        </>}
      </g>
      <g className="lab-shoulder" transform="translate(20 48) rotate(-98)">
        <path d="M1-6 Q13-14 32-7M4 8H29" stroke="#66859d" strokeWidth="2.3"/>
        <path d="M2-7H23L34-4V5L22 8H2Z" fill={metal} stroke="#b8c8d9"/>
        <path d="M5-4h17l6 2v5l-7 3H5Z" fill={dots}/>
        <Joint r={8.5}/>
      </g>
      <g className="lab-arm" transform="translate(15 15) rotate(10)">
        <path d="M2-6Q14-14 29-5" stroke="currentColor" strokeWidth="1.5"/>
        <path d="M0-7H22L37-4V4L15 7H0Z" fill={metal} stroke="#afc3d4"/>
        <path d="M6-3H30L33 3H6Z" fill={dots}/>
        <path d="M9 5h11" stroke="currentColor" strokeWidth="1.6"/>
        <Joint r={8}/>
      </g>
      <g className="lab-wrist" transform="translate(52 22) rotate(40)">
        <path d="M0-4h9v8H0Z" fill={metal} stroke="#95a9bd"/>
        {role==="scan" && <g className="lab-eye">
          <path d="M6-6h7l3 3v6l-3 3H6Z" fill={metal} stroke="#c0d4ea"/>
          <path d="M15-3v6" stroke="currentColor" strokeWidth="3"/>
        </g>}
        {role==="build" && <path d="M7 0h6m4-4-4 2v4l4 2" stroke="#ffcb73" strokeWidth="3.3" strokeLinejoin="round"/>}
        {role==="compute" && <>
          <path d="m7 0 4-7h7m-11 7 4 7h7" stroke="#c8d7f1" strokeWidth="2.6" strokeLinejoin="round"/>
          <g transform="translate(18 0) rotate(-45)" stroke="currentColor" strokeWidth="1.2">
            <path d="M0-9 8-5V5L0 9-8 5V-5Z" fill="#452477"/>
            <path d="M-8-5 0 0 8-5M0 0V9M-8-5 0-9 8-5 0 0Z" fill="#a586ff"/>
          </g>
        </>}
        {role==="check" && <path d="M6 0h9m0-7V7" stroke="currentColor" strokeWidth="4" strokeLinecap="round"/>}
        <Joint r={5.8}/>
      </g>
    </g>
  </svg>;
});

function Core() {
  return <span className="lab-core" aria-hidden="true">
    <span className="lab-axis"><span className="lab-crystal">
      {["rotateY(0deg)", "rotateY(90deg)", "rotateY(180deg)", "rotateY(270deg)", "rotateX(90deg)", "rotateX(-90deg)"]
        .map(turn=><i key={turn} style={{transform: turn+" translateZ(var(--radius))"}}/>)}
    </span></span>
    <span className="lab-orbit"/>
  </span>;
}

// Decorative ranks share each station's filter. They do not count workers.
const Squad = memo(function Squad() {
  const id="unit"+useId().replace(/:/g,"");
  return <svg viewBox="0 0 100 38" aria-hidden="true" className="lab-squad">
    <defs>
      <g id={id} strokeLinejoin="round" strokeWidth="1">
        <path d="M-17 16 -15 8 -8 5 -5 6V2H5V6L8 5 15 8 17 16Z" fill="#041617" stroke="#65bca6"/>
        <path d="m-16 14 3-5 5-2 3 3-4 4Zm32 0-3-5-5-2-3 3 4 4Z" fill="#36786d"/>
        <path d="m-5 10 5 3 5-3M0 13v3" fill="none" stroke="#80ffe1"/>
        <path d="M-9-4 -8-10 -4-13H4L8-10 9-4 7 3 3 8H-3L-7 3Z" fill="#10282a" stroke="#8bdcca"/>
        <path d="m-8-7 5-5h6l5 5-3 1-2-3h-6l-2 3Z" fill="#649b91"/>
        <path d="m-8-5 8 1 8-1-2 5-6 2-6-2Z" fill="#020909" stroke="#416f6b"/>
        <path d="M-6-2 0-1 6-2" fill="none" stroke="#73ffbc" strokeWidth="2"/>
        <path d="m-5 2 3 2v2m7-4-3 2v2" fill="none" stroke="#82b6a9"/>
      </g>
    </defs>
    {[-2,-1,0,1,2].map(i=><use key={i} href={"#"+id} opacity=".45"
      transform={"translate("+(50+i*19)+" 10) scale(.57)"}/>)}
    {[-1,1].map(i=><use key={i} href={"#"+id} opacity=".8"
      transform={"translate("+(50+i*25)+" 18) scale(.78)"}/>)}
    <g className="lab-captain"><use href={"#"+id} transform="translate(50 21)"/></g>
  </svg>;
});

function Bus({index,choose}: {index: number; choose:(role:Role)=>void}) {
  const role=(["scan","compute","build","check"] as const)[index];
  return <div className={"lab-bus lab-bus-"+index}>
    <button className="lab-rank" type="button" aria-label={"Отряд · "+roles[role]} title={roles[role]} onClick={()=>choose(role)}>
      <Squad/>
    </button>
    <svg aria-hidden="true" className="lab-links" viewBox="0 0 100 24" preserveAspectRatio="none" stroke="currentColor" fill="none">
      <path d="M0 12H100M0 7h20l9-6h42l9 6h20M0 17h12l11 6h55l10-6h12" opacity=".35"/>
      <path d="M0 12H100" strokeDasharray="6 16" className="lab-current" strokeWidth="1.4"/>
    </svg>
    <i className="lab-packet"/><i className="lab-packet"/>
  </div>;
}

export default function RobotLab({active, filter, counts, choose, open, toggle, color, step, moving}: {
  active: Role | null; filter: Role | null; counts: Record<Role, number>;
  choose: (role: Role) => void; open: boolean; toggle: () => void;
  color: string; step: string; moving: boolean;
}) {
  const bot = (role: Role) => {
    const title = roles[role] + " · " + counts[role];
    return <button type="button" className={"lab-station lab-" + role}
      aria-label={title} title={title} aria-pressed={filter === role} data-active={active === role}
      onClick={() => choose(role)}>
      <Robot role={role}/>
    </button>;
  };
  return <div className="lab" data-moving={moving} style={{"--signal":color} as CSSProperties}>
    <LabWave moving={moving} step={step}/>
    <div className="lab-track" role="group" aria-label="Ход работы по типам действий">
      {bot("scan")}<Bus index={0} choose={choose}/>{bot("compute")}<Bus index={1} choose={choose}/>
      <button type="button" className="lab-center" aria-label="Показать сводку действий"
        title="Сводка действий" aria-expanded={open} onClick={toggle}><Core/></button>
      <Bus index={2} choose={choose}/>{bot("build")}<Bus index={3} choose={choose}/>{bot("check")}
    </div>
    {step && <div key={step} className="lab-signal"/>}
  </div>;
}
