// Render the two patched components with local application styles and synthetic positions.
const {chromium} = require("playwright-core");
const assert = require("node:assert/strict");
const path = require("node:path");
const root = path.resolve(process.argv[2], "webui/assets");
(async () => {
  const browser = await chromium.launch({
    executablePath: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
    args: ["--disable-background-networking", "--disable-sync", "--no-first-run"]
  });
  try {
    const page = await browser.newPage({offline: true, serviceWorkers: "block", locale: "ru-RU"});
    const errors = [];
    page.on("pageerror", e => errors.push(e.message));
    await page.route("**/*", r => r.abort());
    await page.setContent('<html lang="ru" data-bs-theme="dark"><body class="trading-layout">' +
      '<div class="card shadow-sm mb-4" id="ordersSec"><section id="profitWatch" class="px-3 py-3 border-bottom" hidden></section></div>' +
      '<div id="exit" class="px-3"></div></body></html>');
    for (const f of ["bootstrap/bootstrap.min.css", "../custom.css", "profit_watch.css", "terminal.css"])
      await page.addStyleTag({path: path.join(root, f)});
    for (const f of ["position_protection.js", "profit_watch.js"])
      await page.addScriptTag({path: path.join(root, f)});
    for (const width of [1280,768,390,320]) {
      await page.setViewportSize({width, height: 880});
      for (const mode of ["now","watch"]) {
        for (const qty of [5,3,0]) {
          await page.evaluate(({mode, qty}) => {
            document.getElementById("ordersSec").dataset.view = mode;
            const v={exit: {state: "review", remaining: qty, reason: "Проверьте заявки и исполнения у брокера."}};
            const current=qty>0;
            const p={sandbox:true,positions:current?[{ticker:"SBER",qty}]:[],positionReferences:{SBER:v}};
            const now=Date.now();
            TraderTipProfitWatch.receive({tradeOn:true},new Map(),now+5000);
            TraderTipProfitWatch.render(document.getElementById("profitWatch"),p,true,()=>current,now);
            document.getElementById("exit").innerHTML=TraderTipPositionProtection.exitHTML(current?v:null,current,String);
          },{mode,qty});
          for(const selector of ["#exit .position-exit","#profitWatch .pw-action"]){
            const el=page.locator(selector);
            if(qty){
              assert.ok(await el.isVisible(),width+" "+mode+" "+selector);
              assert.ok((await el.innerText()).includes("Выход по формуле не завершён · осталось "+qty+" шт."));
              assert.ok(await el.evaluate(x=>x.scrollWidth<=x.clientWidth+1));
            }else assert.equal(await el.count(),0);
          }
          assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
        }
      }
    }
    assert.deepEqual(errors,[]);
    console.log("Chrome проверил 24 состояния двух панелей на четырёх ширинах.");
  } finally { await browser.close(); }
})().catch(e=>{console.error(e.message);process.exitCode=1});
