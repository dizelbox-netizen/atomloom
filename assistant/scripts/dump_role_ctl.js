JSON.stringify({
  dialog: (document.querySelector('.g-dialog.cc-acl-edit')||document.querySelector('[class*="dialog"]')) ?
    (document.querySelector('.g-dialog.cc-acl-edit')||document.querySelector('[class*="dialog"]')).innerText.slice(0,1200) : 'NODIALOG',
  roleControls: Array.from(document.querySelectorAll('.g-dialog.cc-acl-edit *, [class*="dialog"] *')).filter(
    el => el.innerText && el.innerText.trim() === 'Роли'
  ).map(el => ({
    tag: el.tagName, cls: String(el.className).slice(0,90), parent: String(el.parentElement.className).slice(0,90)
  })).slice(0,6),
  selects: Array.from(document.querySelectorAll('.g-dialog.cc-acl-edit [class*="select"], [class*="dialog"] [class*="select"]')).map(
    s => ({cls: String(s.className).slice(0,80), text:(s.innerText||'').trim().slice(0,80)})
  ).slice(0,10)
})
