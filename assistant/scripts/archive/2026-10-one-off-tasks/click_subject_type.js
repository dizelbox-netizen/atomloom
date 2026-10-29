(function(){
  var items = Array.from(document.querySelectorAll('.g-popup.cc-acl-edit-dialog-new__subject-row-popup [class*="list-item-view"], [class*="list-item-view"]'));
  var target = null;
  for (var i=0;i<items.length;i++){
    var t = (items[i].innerText||'').replace(/\s+/g,' ').trim();
    if (t === 'Пользовательские аккаунты') { target = items[i]; break; }
  }
  if (!target) return "NO_TYPE_ITEM";
  target.click();
  return "TYPE_CLICKED";
})()
