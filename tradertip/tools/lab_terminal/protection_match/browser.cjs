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
      await page.waitForSelector('#deals tr',{timeout:4000})
      assert.equal(await page.locator('#deals tr').count(),102)
      assert.match(await page.locator('#change').innerText(),/795,70/)
      await page.selectOption('#sort','desc')
      assert.match(await page.locator('#deals tr').first().innerText(),/576,01/)
      const count=await page.evaluate(()=>{
        const choose=(id,value)=>{
          const s=document.getElementById(id)
          s.value=value
          s.dispatchEvent(new Event('change'))
        }
        let tested=0
        for(const key of Object.keys(data)){
          const x=data[key]
          key.split('/').forEach((v,i)=>choose(['mode','period','delay','cost'][i],v))
          for(const sort of ['asc','desc','time']){
            choose('sort',sort)
            if(document.documentElement.scrollWidth>innerWidth || /NaN|Infinity|undefined/.test(document.body.innerText))throw Error('layout')
            if(el('change').textContent!==money(x.r.totalRub) || el('over').children.length!==3)throw Error('scenario')
            const rows=Array.from(el('deals').rows)
            if(rows.length!==+x.r.earlier)throw Error('coverage')
            const ordered=[...x.positions].sort((a,b)=>sort==='time'?a[0].localeCompare(b[0]):(a[7]-b[7])*(sort==='asc'?1:-1))
            for(const [i,row] of rows.entries()){
              if(row.cells.length!==8||row.cells[0].textContent!==ordered[i][1]||row.cells[7].textContent!==money(ordered[i][7]))throw Error('order')
            }
            tested++
          }
        }
        return tested
      })
      assert.equal(count,48)
      console.log(width,count)
    }
    assert.deepEqual(errors,[])
  }finally{await browser.close()}
})().catch(err=>{console.error(err.message);process.exitCode=1})
