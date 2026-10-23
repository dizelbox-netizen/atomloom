JSON.stringify({
  buttons: Array.from(document.querySelectorAll('button')).map(b => ({
    t: (b.innerText||'').trim().slice(0,60),
    cls: String(b.className).slice(0,80)
  })).filter(x=>x.t),
  labels: Array.from(document.querySelectorAll('label,span,div')).filter(
    el => el.children.length===0 && el.innerText && el.innerText.trim().length<60 && el.offsetParent!==null
  ).slice(0,40).map(el=>({tag:el.tagName, t:el.innerText.trim().slice(0,50), cls:String(el.className).slice(0,50)}))
})
