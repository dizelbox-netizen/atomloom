const {chromium}=require('playwright-core');
const {pathToFileURL}=require('node:url');
const path=require('node:path');
const assert=require('node:assert/strict');
const url=pathToFileURL(path.resolve(process.argv[2],'index.html')).href;
(async()=>{
 const browser=await chromium.launch({executablePath:'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
   args:['--disable-background-networking','--disable-sync','--no-first-run']});
 try{
  const page=await browser.newPage({locale:'ru-RU',timezoneId:'UTC',serviceWorkers:'block'});
  const errors=[];
  page.on('pageerror',e=>errors.push(e.message));
  await page.route('**/*',route=>{
   if(route.request().url()===url)return route.continue();
   errors.push('unexpected network access');
   return route.abort();
  });
  for(const width of [1280,768,390,320]){
   await page.setViewportSize({width,height:880});
   await page.goto(url);
   const totals=await page.evaluate(()=>{
     const choose=(key,value)=>{el(key).value=value;el(key).dispatchEvent(new Event('change'))};
     let n=0,m=0;
     for(const a of data){
       for(const key of ['period','delay','cost'])choose(key,a[key]);
       choose('state','all');
       choose('effect','all');
       if(arm!==a||selected.length!==a.accounts[0].entries||el('accounts').children.length!==3)throw Error('scenario');
       for(let i=0;i<selected.length;i++){
         if(i&&i%10===0)el('next').click();
         el('list').children[i%10].click();
         const r=selected[i],box=el('detail');
         if(!box.textContent.includes(r[0]+' №'+r[1])||!box.textContent.includes(clock(r[2]))||
             !box.textContent.includes(money(r[5]))||!box.textContent.includes(money(r[6]))||
             !box.textContent.includes(money(r[7]))||box.querySelectorAll('li').length!==r[11].length)throw Error('detail');
         for(const o of r[11])if(!box.textContent.includes(reasons[o[2]]))throw Error('resolution');
         n++;m+=r[11].length;
       }
       if(!el('next').disabled)throw Error('last page');
       el('prev').click();
       if(start!==Math.floor((selected.length-1)/10)*10-10)throw Error('back');
       for(const s of ['none','expired','standard','profit_exit','rebound_exit']){
         choose('state',s);
         for(const e of ['gain','harm','same','all']){
           choose('effect',e);
           const count=a.items.filter(r=>r[4]===s&&(e==='all'||(e==='gain'?r[7]>0:e==='harm'?r[7]<0:r[7]===0))).length;
           if(selected.length!==count||el('list').children.length!==Math.min(10,count))throw Error('filter');
           if(document.documentElement.scrollWidth>innerWidth)throw Error('layout');
         }
       }
       choose('state','all'); choose('ticker','VKCO');
       if(!selected.length||selected.some(r=>r[0]!=='VKCO'))throw Error('ticker');
       choose('ticker','all');
     }
     return [n,m];
   });
   assert.deepEqual(totals,[3216,3302]);
   console.log(width,totals);
  }
  assert.deepEqual(errors,[]);
 } finally {await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});
