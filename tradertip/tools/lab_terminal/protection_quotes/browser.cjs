const {chromium}=require('playwright-core');
const {pathToFileURL}=require('node:url');
const path=require('node:path');
const assert=require('node:assert/strict');
const source=pathToFileURL(path.resolve(process.argv[2],'index.html')).href;
(async()=>{
  const browser=await chromium.launch({executablePath:'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    args:['--disable-background-networking','--disable-sync','--no-first-run']});
  try{
    const page=await browser.newPage({locale:'ru-RU',timezoneId:'UTC',serviceWorkers:'block'});
    const errors=[];
    page.setDefaultTimeout(4000);
    page.on('pageerror',e=>errors.push(e.message));
    await page.route('**/*',r=>{if(r.request().url()===source)return r.continue();errors.push('external access');return r.abort()});
    for(const width of [1440,768,390,320]){
      await page.setViewportSize({width,height:860});
      await page.goto(source);
      assert.deepEqual(errors,[]);
      for(const k of ['book_stop','book_profit','book_refused','book_unknown']){
        await page.click('[data-id="'+k+'"]');
        assert.equal(await page.inputValue('#sample'),k);
      }
      const n=await page.evaluate(()=>{
        const expect={book_no_bounce:'не вернула 80%',book_too_deep:'выше допустимых',book_below_trigger:'не достигли порога',
          book_after_bounce:'величина отката',book_recovery_sale:'сокращения убытка',book_unknown:'требует сверки',book_refused:'Ошибка при размещении',book_stop:'приоритетом',
          book_thin:'недостаточно',book_profit:'сигналов защиты 1',book_retry:'Стакан запрошен повторно',
          candle_no_volume:'равен нулю',candle_source:'Ошибка источника свечей',legacy:'нет подробностей'};
        const options=document.querySelectorAll('option');
        for(const option of options){
          const k=option.value;
          select.value=k;
          select.dispatchEvent(new Event('change'));
          const message=$('#orderCycle').textContent, decision=$('#decision').textContent;
          if(expect[k]&&!message.includes(expect[k]))throw Error(k+' missing detail');
          if(k!=='legacy'&&!message.startsWith(data.panel[k].cycleMessage))throw Error(k+' changed status');
          if(!message.includes('МСК')||/Позиции проверены|undefined|NaN/.test(document.body.innerText))throw Error(k+' placeholder');
          if(k==='book_unknown'&&(!decision.includes('Требуется сверка')||decision.includes('отклонена')))throw Error(k+' unknown');
          if(k==='book_refused'&&!decision.includes('отклонена'))throw Error(k+' refused');
          if($('#cards').lastElementChild.firstElementChild.textContent!=='—')throw Error(k+' fill claim');
          if(document.documentElement.scrollWidth>window.innerWidth)throw Error(k+' overflow');
        }
        return new Set(Array.from(options,x=>x.value)).size;
      });
      assert.equal(n,57);
      assert.deepEqual(errors,[]);
      console.log(width,n);
    }
  }finally{await browser.close()}
})().catch(e=>{console.error(e.message);process.exitCode=1});
