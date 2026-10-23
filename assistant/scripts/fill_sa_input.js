(function(){
  var inputs = Array.from(document.querySelectorAll('input')).filter(
    i => i.type==='text' && i.placeholder && i.placeholder.indexOf('Имя') !== -1
  );
  if (!inputs.length) return "NO_INPUT";
  var el = inputs[0];
  var setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value').set;
  setter.call(el, 'ajev1hd06mt005j41qn4');
  el.dispatchEvent(new Event('input', {bubbles:true}));
  el.dispatchEvent(new Event('change', {bubbles:true}));
  return "FILLED:" + el.value;
})()
