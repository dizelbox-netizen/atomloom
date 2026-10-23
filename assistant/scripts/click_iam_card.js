(function(){
  var links = Array.from(document.querySelectorAll('a, [role="link"], [class*="link"]'));
  var target = null;
  for (var i=0;i<links.length;i++){
    var t = (links[i].innerText||'').replace(/\s+/g,' ').trim();
    if (t.indexOf('Identity and Access Management') !== -1) { target = links[i]; break; }
  }
  if (!target) return "NO_IAM_LINK";
  var opts = {bubbles:true, cancelable:true, composed:true, view:window};
  target.dispatchEvent(new MouseEvent('mousedown', opts));
  target.dispatchEvent(new MouseEvent('mouseup', opts));
  target.dispatchEvent(new MouseEvent('click', opts));
  return "IAM_CLICKED:"+(target.href||(target.getAttribute('href')||''));
})()
