(function(){
  var items = document.querySelectorAll('[data-marker="item"], [data-marker="item_view"], [class*="iva-item"]');
  var out=[];
  var seen={};
  items.forEach(function(it){
    var a = it.querySelector('a[data-marker="item-title"]') || it.querySelector('a');
    if(!a) return;
    var href=(a.getAttribute('href')||'').split('?')[0];
    var idm = href.split('_').pop();
    if(seen[idm]) return;
    seen[idm]=1;
    var getTxt=function(sel){var el=it.querySelector(sel);return el?(el.innerText||'').trim().replace(/\s+/g,' '):'';};
    var img=it.querySelector('img');
    out.push(JSON.stringify({
      title:getTxt('[data-marker="item-title"], h3').slice(0,110),
      price:getTxt('[data-marker="item-price"]').slice(0,40),
      priceM2:getTxt('[data-marker="item-price-with-suffix"]').split('·').pop().trim().slice(0,30),
      addr:getTxt('[data-marker="item-address"]').slice(0,90),
      params:getTxt('[data-marker="item-specific-params"]').slice(0,120),
      date:getTxt('[data-marker="item-date"]').slice(0,50),
      img: img ? (img.getAttribute('src')||img.getAttribute('data-src')||'').split('.avito.st/').pop().slice(0,60) : '',
      abs: href.indexOf('http')===0 ? href : ('https://www.avito.ru'+href)
    }));
  });
  return '[' + out.join(',\n') + ']';
})()
