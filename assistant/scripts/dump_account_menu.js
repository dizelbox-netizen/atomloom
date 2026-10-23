JSON.stringify((function(){
  var out = {};
  out.popups = Array.from(document.querySelectorAll('[class*="popup"][class*="open"], [class*="modal"], [role="dialog"]')).map(
    p => ({cls:String(p.className).slice(0,60), t:(p.innerText||'').trim().replace(/\s+/g,' ').slice(0,300)})
  ).filter(x=>x.t).slice(0,8);
  out.account = Array.from(document.querySelectorAll('button [class*="user"], [class*="user-menu"], [data-testid*="user"], [class*="current-user"]')).map(
    e => (e.innerText||'').trim().replace(/\s+/g,' ').slice(0,80)
  ).filter(Boolean).slice(0,6);
  return out;
})())
