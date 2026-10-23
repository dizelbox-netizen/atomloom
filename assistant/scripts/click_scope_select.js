(function(){
  var dlg = document.querySelector('.g-dialog.g-modal_open') || document.querySelector('.g-dialog');
  var scope = dlg || document;
  var targets = Array.from(scope.querySelectorAll('.g-select-control__button, [class*="select-control__button"]'));
  var target = null;
  for (var i=0;i<targets.length;i++){
    if (targets[i].offsetParent !== null && (targets[i].innerText||'').replace(/\s+/g,' ').trim() === '—') { target = targets[i]; break; }
  }
  if (!target) return "NO_SCOPE_SELECT";
  target.click();
  return "SCOPE_CLICKED_HTML";
})()
