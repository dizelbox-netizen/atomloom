JSON.stringify((function(){
  var out = {popups:[]};
  var pops = Array.from(document.querySelectorAll('[class*="popup"][class*="open"], [role="listbox"], [class*="role-picker"], [class*="menu"]'));
  for (var rp=0; rp<pops.length; rp++){
    var p = pops[rp];
    out.popups.push({cls:String(p.className).slice(0,70), t:(p.innerText||'').trim().replace(/\s+/g,' ').slice(0,200)});
  }
  out.items = Array.from(document.querySelectorAll('[role="option"], [class*="list-item"]')).map(
    el => ({cls:String(el.className).slice(0,50), t:(el.innerText||'').trim().replace(/\s+/g,' ').slice(0,60), vis:el.offsetParent!==null})
  ).filter(x=>x.t).slice(0,40);
  out.inputs = Array.from(document.querySelectorAll('input')).map(i=>({ph:i.placeholder||'', v:i.value.slice(0,30), vis:i.offsetParent!==null})).slice(0,10);
  return out;
})())
