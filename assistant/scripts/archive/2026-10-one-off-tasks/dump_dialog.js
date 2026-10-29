JSON.stringify({
  modals: Array.from(document.querySelectorAll('[class*="modal"], [class*="Modal"], [role="dialog"], [class*="dialog"]')).map(m=>({
    cls:String(m.className).slice(0,80), text:(m.innerText||'').trim().slice(0,200)
  })).slice(0,6),
  buttons: Array.from(document.querySelectorAll('button')).map(b=>({
    t:(b.innerText||'').trim().slice(0,60), cls:String(b.className).slice(0,70),
    dis: b.disabled
  })).filter(x=>x.t && x.cls.indexOf('Item-module')===-1),
  inputs: Array.from(document.querySelectorAll('input,textarea')).map(i=>({
    type:i.type, ph:i.placeholder, name:i.name, cls:String(i.className).slice(0,60)
  })).slice(0,10)
})
