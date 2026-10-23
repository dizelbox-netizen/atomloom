(function(){
  var dlg = document.querySelector('.g-dialog.g-modal_open') || document.querySelector('.g-dialog');
  if (!dlg) return "NO_DIALOG";
  var inputs = Array.from(dlg.querySelectorAll('input'));
  var desc = null;
  for (var i=0;i<inputs.length;i++){
    if (inputs[i].type === 'text' && (inputs[i].placeholder||'') === '' ) { desc = inputs[i]; break; }
  }
  if (desc) {
    var setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value').set;
    setter.call(desc, 'yandexgpt executor (via agent)');
    desc.dispatchEvent(new Event('input', {bubbles:true}));
    desc.dispatchEvent(new Event('change', {bubbles:true}));
  }
  var btns = Array.from(dlg.querySelectorAll('button'));
  var create = null;
  for (var j=0;j<btns.length;j++){
    if ((btns[j].innerText||'').replace(/\s+/g,' ').trim() === 'Создать' && !btns[j].disabled) { create = btns[j]; break; }
  }
  if (!create) return "NO_CREATE_BTN";
  var opts = {bubbles:true, cancelable:true, composed:true, view:window};
  create.dispatchEvent(new MouseEvent('mousedown', opts));
  create.dispatchEvent(new MouseEvent('mouseup', opts));
  create.dispatchEvent(new MouseEvent('click', opts));
  return "CREATED";
})()
