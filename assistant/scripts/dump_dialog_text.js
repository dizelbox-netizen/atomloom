JSON.stringify((function(){
  var out = {dialogs:[]};
  Array.from(document.querySelectorAll('[class*="dialog"][class*="open"], .g-dialog, [role="dialog"], [class*="modal"][class*="open"]')).forEach(d => {
    var cls = String(d.className);
    if (out.dialogs.some(x=>x.cls===cls && x.text===(d.innerText||''))) return;
    out.dialogs.push({cls:cls.slice(0,60), text:(d.innerText||'').trim().replace(/\s+/g,' ').slice(0,900), vis:d.offsetParent!==null});
  });
  out.monitors = Array.from(document.querySelectorAll('[class*="Modal"], [class*="modal"], [class*="notification"], [class*="toast"]')).map(
    e => ({cls:String(e.className).slice(0,50), t:(e.innerText||'').trim().replace(/\s+/g,' ').slice(0,300)})
  ).filter(x=>x.t).slice(0,6);
  return out;
})())
