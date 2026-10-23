(function(){
  var dlg = document.querySelector('.g-dialog.g-modal_open') || document.querySelector('.g-dialog');
  if (!dlg) return "NO_DIALOG";
  var btns = Array.from(dlg.querySelectorAll('button'));
  var target = null;
  for (var i=0;i<btns.length;i++){
    var t = (btns[i].innerText||'').trim().replace(/\s+/g,' ');
    if (t === 'Сохранить' && !btns[i].disabled) { target = btns[i]; break; }
  }
  if (!target) return "NO_ENABLED_SAVE:"+btns.map(b=>(b.innerText||'').trim()+(b.disabled?'(dis)':'')).join(',');
  var opts = {bubbles:true, cancelable:true, composed:true, view:window};
  target.dispatchEvent(new MouseEvent('mousedown', opts));
  target.dispatchEvent(new MouseEvent('mouseup', opts));
  target.dispatchEvent(new MouseEvent('click', opts));
  return "SAVE_CLICKED";
})()
