(function(){
  var candidates = Array.from(document.querySelectorAll('a,button,div,span')).filter(
    el => el.innerText && el.innerText.trim() === 'Каталог' &&
          el.offsetParent !== null && (el.tagName === 'A' || el.tagName === 'BUTTON')
  );
  if (!candidates.length) return "NO_CATALOG_TAB";
  candidates[0].click();
  return "CLICKED_CATALOG";
})()
