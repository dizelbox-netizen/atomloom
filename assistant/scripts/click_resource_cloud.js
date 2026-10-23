(function(){
  var opts = Array.from(document.querySelectorAll('.g-segmented-radio-group__option, [class*="segmented"] [class*="option"]'));
  var target = null;
  for (var i=0;i<opts.length;i++){
    var t=(opts[i].innerText||'').replace(/\s+/g,' ').trim();
    if (t === 'Облако' && opts[i].offsetParent !== null) { target = opts[i]; break; }
  }
  if (!target) return "NO_CLOUD_TAB";
  var e = {bubbles:true, cancelable:true, composed:true, view:window};
  target.dispatchEvent(new MouseEvent('mousedown', e));
  target.dispatchEvent(new MouseEvent('mouseup', e));
  target.dispatchEvent(new MouseEvent('click', e));
  return "CLOUD_TAB_CLICKED";
})()
