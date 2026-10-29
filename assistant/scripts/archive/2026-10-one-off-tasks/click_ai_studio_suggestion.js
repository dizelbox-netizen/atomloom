(function(){
  var items = Array.from(document.querySelectorAll('[class*="list-item-view"], [role="option"], [class*="subject-item"]'));
  var target = null;
  for (var i=0;i<items.length;i++){
    var t = (items[i].innerText||'').replace(/\s+/g,' ');
    if (t.indexOf('ai-studio-4189e7') !== -1) { target = items[i]; break; }
  }
  if (!target) return "NO_SUGGESTION";
  target.click();
  return "CLICKED:"+target.innerText.replace(/\s+/g,' ').slice(0,60);
})()
