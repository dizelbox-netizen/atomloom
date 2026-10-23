(function(){
  var el = Array.from(document.querySelectorAll('label')).filter(
    e => e.innerText && e.innerText.trim() === 'Каталог'
  )[0];
  if (!el) return "NO_LABEL";
  el.click();
  return "CLICKED_LABEL";
})()
