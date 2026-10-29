JSON.stringify({
  dialogText: (function(){
    var d=document.querySelector('.g-dialog.cc-acl-edit')||document.querySelector('[class*="dialog"]');
    return d?d.innerText.slice(0,1500):'NODIALOG';
  })(),
  buttons: Array.from(document.querySelectorAll('button')).map(b=>({
    t:(b.innerText||'').trim().slice(0,80), dis:b.disabled,
    cls:String(b.className).slice(0,60)
  })).filter(x=>x.t && x.t.length>2 && ['Отменить','Сохранить','Настроить доступ','+4'].indexOf(x.t)!==-1),
  inputs: Array.from(document.querySelectorAll('input')).map(i=>({
    type:i.type, ph:i.placeholder, val:i.value.slice(0,40), cls:String(i.className).slice(0,50)
  })).slice(0,12)
})
