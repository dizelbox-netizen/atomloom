(function(){
  var btns = Array.from(document.querySelectorAll('button'));
  var candidates = [];
  for (var i=0;i<btns.length;i++){
    var t = (btns[i].innerText||'').replace(/\s+/g,' ').trim();
    if (t.indexOf('Добавить') === 0) candidates.push(btns[i]);
  }
  // кнопка попапа «Добавить (N)» — с числом в скобках
  var target = null;
  for (var j=0;j<candidates.length;j++){
    if (/Добавить\s*\(\d+\)/.test((candidates[j].innerText||'').trim().replace(/\s+/g,' '))) { target = candidates[j]; break; }
  }
  if (!target) {
    return "NO_COUNT_BTN:"+candidates.map(b=>(b.innerText||'').trim().replace(/\s+/g,' ')).join(' | ');
  }
  var opts = {bubbles:true, cancelable:true, composed:true, view:window};
  target.dispatchEvent(new MouseEvent('mousedown', opts));
  target.dispatchEvent(new MouseEvent('mouseup', opts));
  target.dispatchEvent(new MouseEvent('click', opts));
  return "CONFIRMED:"+target.innerText.replace(/\s+/g,' ').trim();
})()
