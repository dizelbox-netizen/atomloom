(function(){
  var items = Array.from(document.querySelectorAll('[class*="list-item-view"], [role="menuitem"], [class*="menu"] > *'));
  var target = null;
  for (var i=0;i<items.length;i++){
    var t=(items[i].innerText||'').replace(/\s+/g,' ').trim().replace(/\s+/g,' ');
    if (t.indexOf('Создать API-ключ') === 0) { target = items[i]; break; }
  }
  if (!target) return "NO_ITEM";
  var opts = {bubbles:true, cancelable:true, composed:true, view:window};
  target.dispatchEvent(new MouseEvent('mousedown', opts));
  target.dispatchEvent(new MouseEvent('mouseup', opts));
  target.dispatchEvent(new MouseEvent('click', opts));
  return "API_KEY_CLICKED";
})()
