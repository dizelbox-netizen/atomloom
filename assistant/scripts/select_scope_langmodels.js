(function(){
  var items = Array.from(document.querySelectorAll('[class*="option"], [class*="list-item"], [role="option"]'));
  var target = null;
  for (var i=0;i<items.length;i++){
    if ((items[i].innerText||'').trim().replace(/\s+/g,' ') === 'yc.ai.languageModels.execute' && items[i].offsetParent !== null) { target = items[i]; break; }
  }
  if (!target) return "NO_OPTION";
  var opts = {bubbles:true, cancelable:true, composed:true, view:window};
  target.dispatchEvent(new MouseEvent('mousedown', opts));
  target.dispatchEvent(new MouseEvent('mouseup', opts));
  target.dispatchEvent(new MouseEvent('click', opts));
  return "SCOPE_SELECTED";
})()
