(function(){
  var items = Array.from(document.querySelectorAll('.g-popup.cc-acl-edit-dialog-new__subject-row-popup [class*="list-item-view"], [class*="list-item-view"], [class*="subject-row"]'));
  var target = null;
  for (var i=0;i<items.length;i++){
    var t = (items[i].innerText||'').replace(/\s+/g,' ');
    if (t.indexOf('dizelbox@yandex.ru') !== -1 || t.indexOf('Евгений Д.') !== -1) { target = items[i]; break; }
  }
  if (!target) return "NO_RESULT";
  var opts = {bubbles:true, cancelable:true, composed:true, view:window};
  target.dispatchEvent(new MouseEvent('mousedown', opts));
  target.dispatchEvent(new MouseEvent('mouseup', opts));
  target.dispatchEvent(new MouseEvent('click', opts));
  return "SUBJECT_CLICKED:"+target.innerText.replace(/\s+/g,' ').slice(0,50);
})()
