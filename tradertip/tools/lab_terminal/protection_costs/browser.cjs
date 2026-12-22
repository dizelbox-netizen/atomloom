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
    page.setDefaultTimeout(3500);
    page.on('pageerror',e=>errors.push(e.message));
    await page.route('**/*',r=>{if(r.request().url()===source)return r.continue();errors.push('external access');return r.abort()});
    for(const width of [1440,768,390,320]){
      await page.setViewportSize({width,height:860});
      await page.goto(source);
      for(const [group,count] of [['loss',12],['profit',8],['all',20]]){
        await page.click('[data-mode="'+group+'"]');
        assert.equal(await page.locator('.row').count(),count);
      }
      const n=await page.evaluate(()=>{
        let tested=0;
        for(const b of document.querySelectorAll('.row')){
          b.click();
          const r=data.rows[+b.dataset.i],slider=document.querySelector('#cursor');
          const msg=document.querySelector('#reason').textContent;
          if(!!r.modelAt!==msg.includes('Расчётный лимит'))throw Error('signal');
          if([3,11].includes(r.index)&&!msg.includes('В обоих случаях цена ниже лимита'))throw Error('delay');
          if(r.index===11&&(!msg.includes('361,500')||!msg.includes('Объём 224 и 121 шт.')))throw Error('OZON');
          if(r.index===3&&!msg.includes('236,450'))throw Error('VKCO');
          if(!document.querySelector('#title').textContent.includes(r.ticker))throw Error('title');
          for(const k of [0, +slider.max]){
            slider.value=k; slider.dispatchEvent(new Event('input'));
            if(document.documentElement.scrollWidth>window.innerWidth || !document.querySelector('#point').textContent.includes(stamp(data.minutes[+b.dataset.i][k][0])))throw Error('point or layout');
            if(/NaN|Infinity/.test(document.querySelector('svg').innerHTML))throw Error('invalid graph');
            tested++;
          }
        }
        return tested;
      });
      assert.equal(n,40);
      assert.deepEqual(errors,[]);
      console.log(width,n);
    }
  }finally{await browser.close()}
})().catch(e=>{console.error(e.message);process.exitCode=1});
