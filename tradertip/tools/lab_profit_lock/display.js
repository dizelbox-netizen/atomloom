  function profitLockDetail(scan) {
    if (!scan) return "";
    const label = scan.shadow === true ? "Контроль прибыли · наблюдение без заявок" : "Контроль прибыли";
    const at = flowTime(scan.checkedAt);
    const state = {
      waiting:"Ждём роста цены на 1%",
      armed:"Следим за снижением на шаг цены",
      triggered:scan.shadow ? "Сигнал на фиксацию" : "Подготовлен лимитный выход",
      below_floor:"После расходов осталось меньше 0,10%",
      floor:"Цена покупки в стакане не покрывает запас 0,10%",
      recovered:"Цена в стакане восстановилась",
      priority:"Есть другое распоряжение по позиции",
      structure:"Действуют уровни исходной стратегии",
      manual:"Ручное подтверждение · автоматической продажи нет",
      book:"Ждём свежую цену на весь объём",
      session:"Ждём торговую сессию", unavailable:"Оценка недоступна"
    };
    if (!at || typeof scan.shadow !== "boolean" || !Object.hasOwn(state,scan.state)) return "Контроль прибыли · оценка недоступна";
    const details = [label, at, state[scan.state]];
    const fmt = (x,n) => x.toLocaleString("ru-RU", {minimumFractionDigits:n, maximumFractionDigits:n, signDisplay:"exceptZero"});
    const peakAt = flowTime(scan.peakAt);
    if (!["priority","structure","unavailable"].includes(scan.state) && Number.isFinite(scan.peak) &&
        Number.isFinite(scan.current) && scan.peak >= scan.current && peakAt &&
        Date.parse(scan.peakAt) <= Date.parse(scan.checkedAt) && Date.parse(scan.peakAt)>0) {
      details.push(scan.basis==="M1"?"M1":"Стакан", "пик " + fmt(scan.peak*100,2) + "% в " + peakAt, "изменение цены от входа " + fmt(scan.current*100,2) + "%");
    }
    if (scan.state==="triggered" && Number.isFinite(scan.projected) && scan.projected>0)
      details.push("при исполнении по лимиту " + fmt(scan.projected,2) + " ₽");
    return details.join(" · ");
  }
