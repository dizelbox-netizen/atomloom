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
          const i=+b.dataset.i,v=position[i];
          if(v.events.length!==r.minutes || v.events.length!==+slider.max+1)throw Error('length');
          if(r.index===20 && (r.minutes!==226||!data.minutes[i].at(-1)[0].includes('15:30:00')))throw Error('late MAGN');
          for(const [id,at] of [['step',v.first],['signal',r.modelAt]]){
            const link=get(id);
            if(link.hidden!==!at)throw Error('jump state');
            if(!at)continue;
            link.click();
            if(data.minutes[i][+slider.value][0]!==at)throw Error('jump');
            if(id==='signal'&&[3,11].includes(r.index)&&(!get('two').innerText.includes('Продажа не проходит')||!get('five').innerText.includes('Продажа не проходит')))throw Error('first signal fill');
          }
          let zero=0,better=0;
          for(let j=0;j<v.events.length;j++){
            const [limit,two,five]=v.events[j];
            if(!(+limit>0))throw Error('limit');
            for(const [lag,trial] of [[2,two],[5,five]]){
              if(!trial)continue;
              const [state,at,px,vol,net]=trial;
              if(Date.parse(at)-Date.parse(data.minutes[i][j][0])!==lag*60000)throw Error('delay timestamp');
              const expected=+px>=+limit?(vol>=20*r.qty?'possible':'volume'):(vol>=20*r.qty?'price':'both');
              if(state!==expected||(state==='possible')!==(net!==null))throw Error('eligibility');
              if(net!==null&&Math.abs(+px*r.qty*.9995-r.paid*1.0005-net)>1e-6)throw Error('net');
            }
            if(two?.[0]==='possible'&&five?.[0]==='possible'){
              const m=Math.min(+two[4],+five[4]);
              if(m>=0)zero++;
              if(v.first&&data.minutes[i][j][0]>=v.first&&m>+r.net)better++;
            }
          }
          if(zero!==v.nonnegative||better!==v.better)throw Error('counts');
          for(const k of [0, +slider.max]){
            slider.value=k; slider.dispatchEvent(new Event('input'));
            if(document.documentElement.scrollWidth>window.innerWidth || !document.querySelector('#point').textContent.includes(stamp(data.minutes[+b.dataset.i][k][0])))throw Error('point or layout');
            if(/NaN|Infinity/.test(document.querySelector('svg').innerHTML))throw Error('invalid graph');
            if(!get('limit').textContent.includes(fmt(v.events[k][0],3)))throw Error('limit display');
            if(k===+slider.max && !['two','five'].every(id=>get(id).textContent.includes('нет полной минуты')))throw Error('last bar');
            if(/undefined|NaN/.test(get('what').textContent))throw Error('display');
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
