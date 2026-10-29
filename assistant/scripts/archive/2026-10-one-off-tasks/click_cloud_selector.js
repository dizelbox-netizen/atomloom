(function(){
  var found = null;
  var all = Array.from(document.querySelectorAll('button, [role="button"], [class*="button"], [class*="header-title"], [class*="selector"], [class*="breadcrumbs"] a, [class*="breadcrumbs"] span, [class*="tenant"]'));
  for (var i=0;i<all.length;i++){
    var t = (all[i].innerText||'').replace(/\s+/g,' ').trim();
    if (t.indexOf('cloud-mistral-766') !== -1 && all[i].offsetParent !== null) { found = all[i]; break; }
  }
  if (!found) return "NO_SELECTOR";
  all = Array.from(document.querySelectorAll('*'));
  // ищем кликабельный предок с class, похожим на дропдаун
  var el = found;
  var steps=0;
  while (el && el !== document.body && steps < 5) {
    var cls = String(el.className||'');
    if (/container|trigger|control|click|header|breadcrumbs|tenant/i.test(cls)) break;
    el = el.parentElement; steps++;
  }
  var opts = {bubbles:true, cancelable:true, composed:true, view:window};
  el.dispatchEvent(new MouseEvent('mousedown', opts));
  el.dispatchEvent(new MouseEvent('mouseup', opts));
  el.dispatchEvent(new MouseEvent('click', opts));
  return "CLOUD_CLICKED on "+(el.tagName+'.'+(el.className||'').toString().slice(0,40)).slice(0,80);
})()
