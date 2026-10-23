(function(){
  var dlg = document.querySelector('.g-dialog.g-modal_open') || document.querySelector('.g-dialog');
  if (!dlg) return "NO_DIALOG";
  var btns = Array.from(dlg.querySelectorAll('button'));
  var target = null;
  for (var i=0;i<btns.length;i++){
    if ((btns[i].innerText||'').trim().replace(/\s+/g,' ') === 'Отменить') { target = btns[i]; break; }
  }
  if (!target) return "NO_CANCEL_BTN";
  var opts = {bubbles:true, cancelable:true, composed:true, view:window};
  target.dispatchEvent(new MouseEvent('mousedown', opts));
  target.dispatchEvent(new MouseEvent('mouseup', opts));
  target.dispatchEvent(new MouseEvent('click', opts));
  return "CANCEL_CLICKED";
})()
