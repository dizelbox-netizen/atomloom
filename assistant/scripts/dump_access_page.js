JSON.stringify((function(){
  var out = {url: location.href, title: document.title};
  out.tabsConsole = 'n/a(from-js)';
  out.hasNastroit = !!Array.from(document.querySelectorAll('button')).find(
    b => (b.innerText||'').replace(/\s+/g,' ').indexOf('Настроить доступ') !== -1);
  out.buttons = Array.from(document.querySelectorAll('button'))
    .map(b => ({t:(b.innerText||'').trim().replace(/\s+/g,' ').slice(0,50), dis:b.disabled,
                vis:b.offsetParent!==null, cls:String(b.className).slice(0,40)}))
    .filter(x=>x.t).slice(0,30);
  out.dialogs = Array.from(document.querySelectorAll('[class*="dialog"], [role="dialog"]')).map(
    d => ({cls:String(d.className).slice(0,60), text:(d.innerText||'').trim().slice(0,400),
           vis:d.offsetParent!==null})).slice(0,6);
  var u = new URL(location.href);
  out.user = u.searchParams.get('user');
  out.resource = u.searchParams.get('resource');
  out.bodyHead = (document.body ? document.body.innerText : '').slice(0,1500);
  return out;
})())
