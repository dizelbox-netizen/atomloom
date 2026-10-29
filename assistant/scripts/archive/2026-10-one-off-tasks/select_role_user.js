(function(){
  var containers = Array.from(document.querySelectorAll('.cc-list__second-level-list-item .cc-list__content-container'));
  var target = null;
  for (var i=0;i<containers.length;i++){
    if ((containers[i].innerText||'').replace(/\s+/g,' ').trim() === 'user') { target = containers[i]; break; }
  }
  if (!target) return "NO_CONTAINER";
  target.click();
  return "CLICKED sel="+target.getAttribute('aria-selected');
})()
