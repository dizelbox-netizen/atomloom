JSON.stringify({
  url: location.href,
  text: (document.body?document.body.innerText:'').slice(0,5000),
  buttons: Array.from(document.querySelectorAll('button')).map(b=>({
    t:(b.innerText||'').trim().slice(0,80), dis:b.disabled, cls:String(b.className).slice(0,60)
  })).filter(x=>x.t && x.t.length>2),
  hasOverlay: !!document.querySelector('[class*="modal"][class*="open"], [role="dialog"]')
})
