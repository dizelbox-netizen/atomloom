(function(){
  var uniq={};
  document.querySelectorAll('a').forEach(function(a){
    var h=(a.getAttribute('href')||'').trim();
    var t=(a.innerText||a.textContent||'').trim().replace(/\s+/g,' ').slice(0,60);
    if(!h) return;
    if(h.indexOf('/kirovskaya_oblast')!==0 && h.indexOf('avito.ru/kirovskaya_oblast')===-1) return;
    if(uniq[h.split('?')[0]]) return;
    uniq[h.split('?')[0]]=t;
  });
  var out=[];
  for(var k in uniq){
    var tt=uniq[k]||'';
    if(/doma|dachi|uchastok|zemel|kottedzh|nedvizhimost|garazh|kvartir/i.test(tt)||/\/doma|\/dachi|\/uchastok|\/nedvizhimost|\/garazh|\/kottedzh|\/kvartir/i.test(k)){ out.push(k+' | '+tt); }
  }
  return out.slice(0,60).join('\n');
})()
