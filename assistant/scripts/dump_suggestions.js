JSON.stringify((function(){
  var out = {};
  out.matches = [];
  var seen = new Set();
  var it = document.createTreeWalker(document.body, NodeFilter.SHOW_ELEMENT);
  var n;
  while (n = it.nextNode()) {
    if (n.children.length || n.offsetParent === null) continue;
    var t = (n.innerText||'').trim();
    if (!t) continue;
    if (/ai-studio|ajev1hd|ai\.languageModels/i.test(t)) {
      if (seen.has(t)) continue; seen.add(t);
      out.matches.push({tag:n.tagName, cls:String(n.className).slice(0,60), t:t.slice(0,80)});
    }
  }
  out.popups = Array.from(document.querySelectorAll('[class*="popup"], [class*="listbox"], [class*="option"], [role="option"], [class*="dropdown"]')).map(
    el => ({cls:String(el.className).slice(0,50), t:(el.innerText||'').trim().replace(/\s+/g,' ').slice(0,60)})
  ).filter(x=>x.t).slice(0,20);
  return out;
})())
