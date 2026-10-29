(function(){
  var input = Array.from(document.querySelectorAll('input')).find(
    i => (i.placeholder||'').indexOf('Имя, идентификатор или электронная почта') !== -1 && i.offsetParent !== null);
  if (!input) return "NO_INPUT";
  input.focus();
  var kv = function(code, key, kc){
    input.dispatchEvent(new KeyboardEvent('keydown', {key:key, code:code, keyCode:kc, which:kc, bubbles:true, cancelable:true}));
    input.dispatchEvent(new KeyboardEvent('keypress', {key:key, code:code, keyCode:kc, which:kc, bubbles:true, cancelable:true}));
    input.dispatchEvent(new KeyboardEvent('keyup', {key:key, code:code, keyCode:kc, which:kc, bubbles:true, cancelable:true}));
  };
  kv('Enter','Enter',13);
  input.blur();
  return "ENTERED val="+input.value;
})()
