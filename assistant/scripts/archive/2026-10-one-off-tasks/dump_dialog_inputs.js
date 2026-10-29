JSON.stringify({
  dialogExists: !!document.querySelector('.g-dialog.cc-acl-edit'),
  inputs: Array.from(document.querySelectorAll('.g-dialog.cc-acl-edit input, .g-dialog.cc-acl-edit textarea')).map(i=>({
    type:i.type, ph:i.placeholder, val:i.value.slice(0,40), cls:String(i.className).slice(0,60),
    visible: i.offsetParent!==null
  })),
  buttons: Array.from(document.querySelectorAll('.g-dialog.cc-acl-edit button')).map(b=>({
    t:(b.innerText||'').trim().slice(0,60), dis:b.disabled, cls:String(b.className).slice(0,50)
  })).filter(x=>x.t)
})
