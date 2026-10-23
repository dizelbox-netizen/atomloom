(function(){
  // найти поле «Роли»: form-row, содержащий label 'Роли', и кликнуть по его правой части
  var rows = Array.from(document.querySelectorAll('.fc-form-row'));
  var target = null;
  for (var i=0;i<rows.length;i++){
    var r = rows[i];
    if (r.innerText && r.innerText.indexOf('Роли') !== -1 &&
        r.innerText.indexOf('Назначить роли') === -1 &&
        r.innerText.indexOf('не выбра') === -1) { target = r; break; }
  }
  if (!target) {
    // fallback: последняя fc-form-row
    target = rows[rows.length-1];
  }
  if (!target) return "NO_ROW";
  // клик по управляющему элементу: кнопка/select/input внутри строки
  var ctl = target.querySelector('button, [class*="select"], [class*="control"], input, [role="button"]');
  if (ctl) { ctl.click(); return "CLICKED_CTL:"+String(ctl.className).slice(0,60); }
  target.click();
  return "CLICKED_ROW";
})()
