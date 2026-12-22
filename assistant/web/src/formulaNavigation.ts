// Only walk the document's step objects. Identically named fields can occur
// in a sample, a typed constant, a caption or a nested control.
export function stepProperty(source:string,id:string,property:"id"|"use"){
  const frames:{kind:string; key?:string}[]=[];
  let marker:{start:number;end:number}|undefined;
  let stepID:string|undefined;
  let found:typeof marker;
  let start=0;
  for(const match of source.matchAll(/"(?:[^"\\]|\\.)*"(?:\s*:)?|[{}[\]]/g)){
    const token=match[0];
    const parent=frames.at(-1);
    if(token==="{" || token==="["){
      const kind=!parent?"root":
        parent.kind==="root" && parent.key==="document" && token==="{"?"document":
        (parent.kind==="document" || parent.kind==="root") && parent.key==="steps" && token==="["?"steps":
        parent.kind==="steps" && token==="{"?"step":"other";
      if(kind==="step"){stepID=undefined;marker=undefined;}
      if(parent)parent.key=undefined;
      frames.push({kind});continue;
    }
    if(token==="}" || token==="]"){
      if(frames.pop()?.kind==="step" && stepID===id){
        if(found || !marker)return;
        found=marker;
      }
      continue;
    }
    if(!parent)continue;
    if(token.endsWith(":")){
      parent.key=JSON.parse(token.slice(0,-1));
      start=match.index!;
    }else if(parent.kind==="step"){
      if(parent.key==="id")stepID=JSON.parse(token);
      if(parent.key===property)marker={start,end:match.index!+token.length};
      parent.key=undefined;
    }
  }
  if(found && !frames.length)return {...found,line:source.slice(0,found.start).split("\n").length};
}

// Shared by HTTP and browser plans. Jump without rewriting the draft,
// switching modes or guessing a row from the order of execution.
export function revealFormulaStep(root:HTMLElement|null,raw:boolean,id:string){
  if(!root)return false;
  if(raw){
    const area=root.querySelector<HTMLTextAreaElement>("textarea[aria-invalid]");
    if(!area)return false;
    const range=stepProperty(area.value,id,"use");
    if(!range)return false;
    area.focus({preventScroll:true});
    area.setSelectionRange(range.start,range.end);
    const height=parseFloat(getComputedStyle(area).lineHeight);
    if(height)area.scrollTop=Math.max(0,range.line-4)*height;
    area.scrollIntoView?.({block:"nearest"});
    return true;
  }
  const row=Array.from(root.querySelectorAll<HTMLDetailsElement>(".flow-step")).find(el=>el.id==="loom-step-"+id);
  if(!row)return false;
  const stage=row.closest<HTMLDetailsElement>(".loom-stage");
  if(stage)stage.open=true;
  row.open=true;
  row.querySelector("summary")?.focus({preventScroll:true});
  row.scrollIntoView?.({block:"start"});
  return true;
}
