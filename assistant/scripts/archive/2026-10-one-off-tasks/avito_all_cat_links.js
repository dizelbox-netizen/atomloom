(function(){
  var uniq = {};
  document.querySelectorAll('a').forEach(function(a){
    var h=(a.getAttribute('href')||'').trim();
    var t=(a.innerText||a.textContent||'').trim().replace(/\s+/g,' ').slice(0,50);
    if(!h) return;
    if(h.indexOf('/kirovskaya_oblast')!==0 && h.indexOf('avito.ru/kirovskaya_oblast')===-1) return;
    var abs = h.indexOf('http')===0 ? h : ('https://www.avito.ru'+h);
    if(uniq[abs]) return;
    uniq[abs]=t;
  });
  var out=[];
  for(var k in uniq){ out.push(k+' | '+(uniq[k]||'')); }
  return out.slice(0,150).join('\n');
})()
