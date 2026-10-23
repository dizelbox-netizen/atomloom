(function(){
  var vis = Array.from(document.querySelectorAll('input')).filter(function(i){return i.offsetParent!==null;});
  var ins = vis.map(function(i){return {ph:(i.placeholder||'').slice(0,50), aria:(i.getAttribute('aria-label')||'').slice(0,50)};});
  var head = document.body.innerText.slice(0,400);
  return JSON.stringify({inputs:ins, head:head});
})()
