(function(){
  var query = 'ajev1hd06mt005j41qn4';
  var input = Array.from(document.querySelectorAll('input')).find(
    i => (i.placeholder||'').indexOf('Имя, идентификатор или электронная почта') !== -1 && i.offsetParent !== null);
  if (!input) return "NO_INPUT";
  var setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value').set;
  setter.call(input, query);
  input.dispatchEvent(new Event('input', {bubbles:true}));
  input.dispatchEvent(new Event('change', {bubbles:true}));
  input.focus();
  return "FILLED:"+input.value;
})()
