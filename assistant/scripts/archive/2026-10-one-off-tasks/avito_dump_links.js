(function(){
  var out=[];
  var seen={};
  document.querySelectorAll('a').forEach(function(a){
    var h=(a.getAttribute('href')||'').trim();
    var t=(a.innerText||a.textContent||'').trim().replace(/\s+/g,' ').slice(0,40);
    if(!h||!t||h.indexOf('http')!==0)return;
    if(/nedvizh|dom|dacha|uchastok|kotterzh|kvartir|garazh|td-tip\b/i.test(t+' '+h)){
      if(!seen[h]){seen[h]=1;out.push(h+' | '+t);}
    }
  });
  return out.slice(0,70).join('\n');
})()
