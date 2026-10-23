(function(){
  var dlg = document.querySelector('.g-dialog.g-modal_open') || document.querySelector('.g-dialog');
  var btn = null;
  var scope = dlg || document;
  var candidates = Array.from(dlg ? dlg.querySelectorAll('button, [role="button"], [class*="button"]') : []);
  for (var i=0;i<candidates.length;i++){
    if ((candidates[i].innerText||'').replace(/\s+/g,' ').indexOf('Добавить роль') !== -1) { btn = candidates[i]; break; }
  }
  if (!btn) {
    var cand2 = Array.from(document.querySelectorAll('button, [role="button"], [class*="button"]'));
    for (var j=0;j<cand2.length;j++){
      if ((cand2[j].innerText||'').replace(/\s+/g,' ').indexOf('Добавить роль') !== -1) { btn = cand2[j]; break; }
    }
  }
  if (!btn) return "NO_ADD_ROLE_BTN";
  btn.click();
  return "CLICKED_ADD_ROLE";
})()
