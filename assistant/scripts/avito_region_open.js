(function(){
  // Найти кликабельный элемент смены региона: текст «Москва» в шапке (обычно <span>).
  var cands = Array.from(document.querySelectorAll('a, span, div, button')).filter(function(el){
    if(el.offsetParent===null) return false;
    var t=(el.innerText||el.textContent||'').trim().replace(/\s+/g,' ');
    return /^Москва/.test(t) && t.length<30;
  });
  if(!cands.length) return 'NO_REGION_BTN';
  // самый мелкий (ближе к тексту) — берём последний
  var el = cands[cands.length-1];
  var ev={bubbles:true,cancelable:true,composed:true,view:window};
  el.dispatchEvent(new MouseEvent('mousedown',ev));
  el.dispatchEvent(new MouseEvent('mouseup',ev));
  el.dispatchEvent(new MouseEvent('click',ev));
  return 'CLICKED:'+(el.innerText||'').trim().replace(/\s+/g,' ');
})()
