(function(){
  var cands = Array.from(document.querySelectorAll('a, div, span, button')).filter(function(el){
    if(el.offsetParent===null) return false;
    var t=(el.innerText||el.textContent||'').trim().replace(/\s+/g,' ');
    return t==='Недвижимость';
  });
  var el = cands[cands.length-1];
  if(!el) return 'NO_CAT';
  var ev={bubbles:true,cancelable:true,composed:true,view:window};
  el.dispatchEvent(new MouseEvent('mousedown',ev));
  el.dispatchEvent(new MouseEvent('mouseup',ev));
  el.dispatchEvent(new MouseEvent('click',ev));
  return 'CLICKED';
})()
