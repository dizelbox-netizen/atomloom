JSON.stringify((function(){
  var out = {popups:[]};
  Array.from(document.querySelectorAll('[class*="popup"][class*="open"], [role="listbox"], [class*="option"], [role="option"]')).forEach(p => {
    var t = (p.innerText||'').trim().replace(/\s+/g,' ').slice(0,120);
    if (t) out.popups.push({cls:String(p.className).slice(0,60), t:t, vis:p.offsetParent!==null});
  });
  return out;
})())
