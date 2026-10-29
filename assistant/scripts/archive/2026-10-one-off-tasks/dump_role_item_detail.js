JSON.stringify((function(){
  var out = {};
  out.checkboxes = Array.from(document.querySelectorAll('[class*="second-level-list-item"] input[type="checkbox"], [role="option"] input[type="checkbox"]')).map(
    c => ({checked:c.checked, vis:c.offsetParent!==null, cls:String(c.className).slice(0,50), parent:(c.parentElement&&String(c.parentElement.className)).slice(0,60)})
  );
  var users = Array.from(document.querySelectorAll('[class*="second-level-list-item"]'));
  out.userItems = users.map(u => ({
    cls:String(u.className).slice(0,70),
    text:(u.innerText||'').trim().replace(/\s+/g,' ').slice(0,40),
    html: u.outerHTML.slice(0,500)
  })).slice(0,4);
  return out;
})())
