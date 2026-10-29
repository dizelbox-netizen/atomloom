JSON.stringify((function(){
  var dlg = document.querySelector('.g-dialog.g-modal_open') || document.querySelector('.g-dialog');
  if (!dlg) return {dialog:false};
  var out = {dialog:true};
  out.selectCtrls = Array.from(dlg.querySelectorAll('[class*="select"], [role="combobox"], [class*="control-button"], [class*="control"]')).map(
    e => ({cls:String(e.className).slice(0,70), t:(e.innerText||'').replace(/\s+/g,' ').trim().slice(0,80), tag:e.tagName})
  ).slice(0,12);
  out.buttons = Array.from(dlg.querySelectorAll('button')).map(b=>({t:(b.innerText||'').replace(/\s+/g,' ').trim(), dis:b.disabled})).filter(x=>x.t);
  return out;
})())
