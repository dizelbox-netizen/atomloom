(function(){
  var btns = Array.from(document.querySelectorAll('button'));
  var target = null;
  for (var i=0;i<btns.length;i++){
    if (btns[i].offsetParent === null) continue;
    if ((btns[i].innerText||'').trim().replace(/\s+/g,' ') === 'Настроить доступ') { target = btns[i]; break; }
  }
  if (!target) return "NO_NASTROIT";
  var opts = {bubbles:true, cancelable:true, composed:true, view:window};
  target.dispatchEvent(new MouseEvent('mousedown', opts));
  target.dispatchEvent(new MouseEvent('mouseup', opts));
  target.dispatchEvent(new MouseEvent('click', opts));
  return "NASTROIT_CLICKED";
})()
