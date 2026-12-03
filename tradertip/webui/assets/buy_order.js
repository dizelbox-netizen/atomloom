(function(root){
  "use strict";
  function constraints(value,ticker,now=Date.now()){
    const from=Date.parse(value?.retrievedAt),until=Date.parse(value?.validUntil);
    if(!value || value.readOnly!==true || value.executionAuthorized!==false || value.ticker!==ticker ||
       !Number.isFinite(from) || !Number.isFinite(until) || from>now+1000 || until<=now || until<=from || until-from>15000){
      throw new Error("Параметры покупки устарели или не подтверждены. Обновите форму.");
    }
    if(value.engineAvailable!==true) throw new Error("Торговый движок не подключён.");
    if(!Number.isSafeInteger(value.lot)||value.lot<=0||!Number.isSafeInteger(value.maxShares)||value.maxShares<value.lot){
      throw new Error("Размер лота не подтверждён брокером.");
    }
    return value;
  }
  function minimum(rules){
    // null means unavailable; zero is an explicitly disabled entry minimum.
    if(!Number.isFinite(rules.entryMinimumValueRUB)||rules.entryMinimumValueRUB<0){
      throw new Error("Минимальная стоимость входа не подтверждена. Проверьте конфигурацию.");
    }
    return rules.entryMinimumValueRUB;
  }
  function quantity(raw){
    const qty=Number(raw);
    if(!Number.isSafeInteger(qty)||qty<=0) throw new Error("Укажите положительное целое количество акций.");
    return qty;
  }
  function price(raw){
    const value=Number(raw);
    if(!Number.isFinite(value)||value<=0) throw new Error("Укажите положительную цену лимитной заявки.");
    return value;
  }
  function validate(rawQty,rawPrice,rules,{reductionQty=0}={}){
    constraints(rules,rules?.ticker);
    const qty=quantity(rawQty),limit=price(rawPrice);
    if(qty%rules.lot!==0) throw new Error(`Количество должно быть кратно лоту: ${rules.lot} шт.`);
    if(qty>rules.maxShares) throw new Error(`Превышен предел количества в заявке: ${rules.maxShares} шт.`);
    const amount=qty*limit;
    if(!Number.isFinite(amount)||amount<=0) throw new Error("Некорректная стоимость заявки.");
    if(reductionQty>0){
      if(!Number.isSafeInteger(reductionQty)||qty>reductionQty) throw new Error("Количество превышает закрываемую позицию.");
    } else if(amount<minimum(rules)){
      throw new Error(`Стоимость входа ниже настроенного минимума: ${rules.entryMinimumValueRUB.toLocaleString('ru-RU')} ₽.`);
    }
    return {qty,price:limit,amount};
  }
  function suggest(budget,rawPrice,rules){
    constraints(rules,rules?.ticker);
    minimum(rules);
    const limit=price(rawPrice);
    if(!Number.isFinite(budget)||budget<=0) return {qty:0,reason:"Бюджет рекомендации не задан. Укажите количество вручную."};
    const count=Math.min(budget/limit,rules.maxShares);
    let qty=Math.floor(count/rules.lot)*rules.lot;
    if(qty*limit>budget) qty-=rules.lot;
    if(qty<=0) return {qty:0,reason:"Бюджета рекомендации недостаточно для одного лота."};
    if(qty*limit<rules.entryMinimumValueRUB) return {qty:0,reason:"Бюджета рекомендации недостаточно для минимальной стоимости входа."};
    return {qty,reason:"Количество округлено вниз к лоту в пределах бюджета рекомендации."};
  }
  const api=Object.freeze({constraints,quantity,price,validate,suggest});
  if(typeof module!=="undefined"&&module.exports) module.exports=api;
  if(root) root.TraderTipBuyOrder=api;
})(typeof window!=="undefined"?window:null);
