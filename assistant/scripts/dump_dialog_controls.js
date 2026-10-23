JSON.stringify((function(){
  var dlg = document.querySelector('.g-dialog.g-modal_open') || document.querySelector('.g-dialog');
  if (!dlg) return {dialog:false};
  var out = {dialog:true};
  out.inputs = Array.from(dlg.querySelectorAll('input, textarea')).map(i=>({
    type:i.type, ph:i.placeholder||'', val:i.value.slice(0,40), cls:String(i.className).slice(0,60),
    vis:i.offsetParent!==null, role:i.getAttribute('role')||''
  }));
  out.selects = Array.from(dlg.querySelectorAll('[class*="control"], [role="listbox"], [class*="select"]')).map(
    s => ({cls:String(s.className).slice(0,70), text:(s.innerText||'').trim().replace(/\s+/g,' ').slice(0,60)})
  ).slice(0,20);
  out.labels = Array.from(dlg.querySelectorAll('label, [class*="label"]')).map(
    l => ({cls:String(l.className).slice(0,50), text:(l.innerText||'').trim().replace(/\s+/g,' ').slice(0,50)})
  ).filter(x=>x.text).slice(0,15);
  out.text = (dlg.innerText||'').trim().slice(0,700);
  return out;
})())
