(function(){
  var btns = Array.from(document.querySelectorAll('button, [role="button"]'));
  var target = null;
  for (var i=0;i<btns.length;i++){
    var t = (btns[i].innerText||'').replace(/\s+/g,' ').trim();
    if (t === 'Учетная запись' && btns[i].offsetParent !== null) { target = btns[i]; break; }
  }
  if (!target) return "NO_ACCOUNT_BTN";
  var opts = {bubbles:true, cancelable:true, composed:true, view:window};
  target.dispatchEvent(new MouseEvent('mousedown', opts));
  target.dispatchEvent(new MouseEvent('mouseup', opts));
  target.dispatchEvent(new MouseEvent('click', opts));
  return "ACCOUNT_CLICKED";
})()
