JSON.stringify({
  url: location.href,
  text: (document.body?document.body.innerText:'').slice(0,3000),
  buttons: Array.from(document.querySelectorAll('button')).map(b=>({
    t:(b.innerText||'').trim().slice(0,70), dis:b.disabled, cls:String(b.className).slice(0,50)
  })).filter(x=>x.t && x.cls.indexOf('Item-module')===-1).slice(0,20)
})
