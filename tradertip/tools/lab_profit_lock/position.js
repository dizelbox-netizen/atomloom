      const s = p.profitLock;
      const plain = '<span class="text-secondary" title="Выход задаёт формула стратегии">По формуле</span>';
      if (!s) return plain;
      const labels = {waiting:"Ждём роста на 1%", armed:"Следим за откатом", below_floor:"Меньше 0,10% после расходов",
        triggered:s.shadow ? "Сигнал без заявки" : "Предложен выход", priority:"Другой выход в работе",
        book:"Ждём свежий стакан", session:"Ждём торговую сессию", manual:"Ручное подтверждение",
        unavailable:"Нет подтверждения", structure:"По уровням стратегии"};
      const t = Date.parse(s.checkedAt);
      const recent = Number.isFinite(t) && Date.now()-t < 360000 && Date.now() >= t-5000;
      const caption = recent && Object.hasOwn(labels,s.state) ? labels[s.state] : "Нужна свежая оценка";
      const stamp = Number.isFinite(t) ? new Date(t).toLocaleTimeString("ru-RU",{timeZone:"Europe/Moscow"})+" МСК" : "";
      const basis = s.basis === "M1" ? "M1" : "Стакан";
      const data = s.peakPrice>0 && s.price>0 && Number.isFinite(s.peakPrice) && Number.isFinite(s.price)
        ? basis+" · пик "+format(s.peakPrice)+" → "+format(s.price)+" ₽" : "";
      const hint = [s.shadow ? "Наблюдение без заявок" : "Проактивная фиксация в Sandbox",stamp,data,
        "После роста от 1% следим за снижением на шаг цены. Минимум по лимиту после расходов 0,10%. Исполнение не гарантировано."].filter(Boolean).join(" · ");
      return plain+'<small class="d-block text-body-secondary text-break" title="'+escape(hint)+'">'+
        escape((s.shadow?"Наблюдение · ":"")+caption)+(data?'<br>'+escape(data):"")+'</small>';
