(function(){
  var links = Array.from(document.querySelectorAll('a, [role="link"], [class*="link"], td, [class*="name"]'));
  var target = null;
  for (var i=0;i<links.length;i++){
    var t = (links[i].innerText||'').replace(/\s+/g,' ').trim();
    if (t === 'ai-studio-4189e7' || t.indexOf('ai-studio-4189e7 Сервисный аккаунт для') !== -1) { target = links[i]; break; }
  }
  if (!target) { var all=Array.from(document.querySelectorAll('*')); for (var j=0;j<all.length;j++){ if ((all[j].innerText||'').trim().replace(/\s+/g,' ')==='ai-studio-4189e7' && all[j].children.length===0){target=all[j];break;} } }
  if (!target) return "NO_SA_ROW";
  var el = target; var steps=0;
  while (el && el.tagName!=='A' && el.tagName!=='TR' && el!==document.body && steps<4){ el=el.parentElement; steps++; }
  var opts = {bubbles:true, cancelable:true, composed:true, view:window};
  el.dispatchEvent(new MouseEvent('mousedown', opts));
  el.dispatchEvent(new MouseEvent('mouseup', opts));
  el.dispatchEvent(new MouseEvent('click', opts));
  return "SA_OPEN:"+(el.tagName+'.'+(el.className||'').toString().slice(0,40));
})()
