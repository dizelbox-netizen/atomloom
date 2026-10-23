(function(){
  var role = 'allModels';
  var input = Array.from(document.querySelectorAll('input')).find(
    i => (i.placeholder||'').trim() === 'Поиск' && i.offsetParent !== null);
  if (!input) return "NO_SEARCH_INPUT";
  var setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value').set;
  setter.call(input, role);
  input.dispatchEvent(new Event('input', {bubbles:true}));
  input.dispatchEvent(new Event('change', {bubbles:true}));
  input.focus();
  return "SEARCHED:"+input.value;
})()
