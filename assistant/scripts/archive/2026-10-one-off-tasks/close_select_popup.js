(function(){
  var dlg = document.querySelector('.g-dialog.g-modal_open') || document.querySelector('.g-dialog');
  if (!dlg) return "NO_DIALOG";
  var hdr = dlg.querySelector('.g-dialog-header') || dlg;
  var opts = {bubbles:true, cancelable:true, composed:true, view:window};
  hdr.dispatchEvent(new MouseEvent('mousedown', opts));
  hdr.dispatchEvent(new MouseEvent('mouseup', opts));
  hdr.dispatchEvent(new MouseEvent('click', opts));
  return "POPUP_CLOSED";
})()
