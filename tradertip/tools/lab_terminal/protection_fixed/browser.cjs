const {chromium}=require('playwright-core')
const {pathToFileURL}=require('node:url')
const path=require('node:path')
const assert=require('node:assert/strict')
const source=pathToFileURL(path.resolve(process.argv[2],'index.html')).href
;(async()=>{
  const browser=await chromium.launch({executablePath:'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    env:{...process.env,HOME:process.env.TT_BUILD_DIR},args:['--disable-background-networking','--disable-sync','--no-first-run']})
  try {
    const page=await browser.newPage({locale:'ru-RU',timezoneId:'UTC',serviceWorkers:'block'})
    const errors=[]
    page.on('pageerror',e=>errors.push(e.message))
    await page.route('**/*',r=>{
      if (r.request().url()===source) return r.continue()
      errors.push('external request')
      return r.abort()
    })
    for(const width of [1440,768,390,320]){
      await page.setViewportSize({width,height:900})
      await page.goto(source)
      await page.waitForSelector('#risk .bar')
      assert.match(await page.locator('#change').innerText(),/059,07/)
      const count=await page.evaluate(()=>{
        let tested=0
        for(const key of Object.keys(data)){
          const x=data[key]
          key.split('/').forEach((v,i)=>{el(['mode','period','delay','cost'][i]).value=v})
          el('delay').dispatchEvent(new Event('change',{bubbles:true}))
          if(document.documentElement.scrollWidth>innerWidth || /NaN|Infinity|undefined|@@/.test(document.body.innerText))throw Error('layout')
          if(el('change').textContent!==delta(x.changeRub) || el('chart').children.length!==3)throw Error('change')
          if(!el('risk').textContent.includes(x.originalNegative+' → '+x.afterNegative))throw Error('losses')
          if(!el('variants').textContent.includes(delta(x.sharedChangeRub)))throw Error('shared')
          if(el('miss').children.length!==5 || !el('orders').textContent.includes(x.filled+'.'))throw Error('fills')
          tested++
        }
        return tested
      })
      assert.equal(count,16)
      console.log(width,count)
    }
    assert.deepEqual(errors,[])
  }finally{await browser.close()}
})().catch(err=>{console.error(err.message);process.exitCode=1})
