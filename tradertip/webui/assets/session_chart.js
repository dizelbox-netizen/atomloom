// Closed trades only. The horizontal scale counts closes, not elapsed minutes.
(() => {
  "use strict";
  const tz = "Europe/Moscow";
  const formatter = new Intl.NumberFormat("ru-RU", {minimumFractionDigits:2, maximumFractionDigits:2});
  const rub = (v, signed=true) => Number.isFinite(v) ?
    (signed && v>=.005 ? "+" : "") + formatter.format(Math.abs(v)<.005 ? 0 : v) + " ₽" : "—";
  const clock = v => new Date(v).toLocaleTimeString("ru-RU", {timeZone:tz});
  const day = v => new Intl.DateTimeFormat("sv-SE",{timeZone:tz}).format(new Date(v ?? Date.now()));
  const shortDate = v => day(v).slice(5).split("-").reverse().join(".");
  const timeLabel = v => shortDate(v) + " · " + clock(v);
  const color = v => v>0 ? "gain" : v<0 ? "loss" : "flat";
  function report(data) {
    const s=data?.summary, trades=data?.trades ?? [];
    if(data?.basis!=="closed_trades_realized_pnl" || data.capitalAvailable!==false ||
       !Array.isArray(trades) || !s || s.count!==trades.length ||
       ![s.total,s.winRate,s.profitFactor,s.wins,s.losses].every(Number.isFinite) ||
       !trades.every(t => t && typeof t.ticker==="string" && Number.isFinite(Date.parse(t.exitTime)) &&
          [t.qty,t.entryPrice,t.exitPrice,t.pnl,t.pnlPct,t.commission].every(Number.isFinite))) throw Error("report");
    const sorted=trades.slice().sort((a,b)=>Date.parse(a.exitTime)-Date.parse(b.exitTime));
    let total=0, high=0, drawdown=0, fees=0;
    const points=sorted.map(t=>{
      total+=t.pnl;
      fees+=t.commission;
      high=Math.max(high,total);
      drawdown=Math.min(drawdown,total-high);
      return {t,total,drawdown:total-high,trade:t.pnl};
    });
    if(!Number.isFinite(fees) || !Number.isFinite(total) || Math.abs(total-s.total)>.005 ||
       s.wins!==trades.filter(t=>t.pnl>=0).length || s.losses!==trades.filter(t=>t.pnl<0).length) throw Error("totals");
    return {points,fees,drawdown,s};
  }
  function chart(canvas, legend, onPick) {
    const ctx=canvas.getContext("2d");
    let points=[], selected=-1, mode="total", empty="Загружаем сделки…", frame, offset=0, step=0;
    const label={total:"Итого",trade:"Сделка",drawdown:"От пика"};
    const fmtAxis=new Intl.NumberFormat("ru-RU",{notation:"compact",maximumFractionDigits:2});
    const schedule=()=>{cancelAnimationFrame(frame);frame=requestAnimationFrame(draw)};
    function draw(){
      const w=canvas.clientWidth, h=canvas.clientHeight, ratio=window.devicePixelRatio||1;
      if(!w||!h||!ctx)return;
      canvas.width=Math.round(w*ratio);canvas.height=Math.round(h*ratio);
      ctx.setTransform(ratio,0,0,ratio,0,0);
      const style=getComputedStyle(canvas);
      const ink=key=>style.getPropertyValue("--"+key).trim();
      const muted=ink("tt-muted"), gain=ink("pulse-gain"), loss=ink("pulse-loss");
      ctx.font="12px system-ui, sans-serif";ctx.fillStyle=muted;
      const n=points.length;
      if(!n){
        ctx.textAlign="center";ctx.fillText(empty,w/2,h/2,w-10);
        legend.textContent="";canvas.tabIndex=-1;
        canvas.setAttribute("aria-label",empty);
        return;
      }
      canvas.tabIndex=0;
      let top=0, bottom=0;
      for(const p of points){top=Math.max(top,p[mode]);bottom=Math.min(bottom,p[mode])}
      const span=(top-bottom)||1;
      const unit=10**Math.floor(Math.log10(span/3));
      const tick=[1,2,2.5,5,10].map(i=>i*unit).find(i=>i>=span/4) || unit*10;
      top=Math.ceil(top/tick)*tick;bottom=Math.floor(bottom/tick)*tick;
      if(top===bottom){top=tick;bottom=-tick}
      const axis=v=>fmtAxis.format(Math.abs(v)<tick/1000?0:v)+" ₽";
      const l=Math.ceil(Math.max(ctx.measureText(axis(bottom)).width,ctx.measureText(axis(top)).width))+15;
      const r=w-24, b=h-25, a=13, width=Math.max(1,r-l);
      const y=v=>a+(top-v)*(b-a)/(top-bottom);
      step=width/Math.max(1,mode==="trade"?n:n-1);
      offset=l+(mode==="trade"||n===1?step/2:0);
      const x=i=>offset+step*i;
      ctx.lineWidth=1;
      for(let i=0;i<=Math.round((top-bottom)/tick);i++){
        const val=top-i*tick, yy=y(val);
        ctx.strokeStyle=ink("tt-line");ctx.fillStyle=muted;
        ctx.globalAlpha=Math.abs(val)<tick/1000 ? 1 : .56;
        ctx.beginPath();ctx.moveTo(l,yy);ctx.lineTo(r,yy);ctx.stroke();ctx.globalAlpha=1;
        ctx.fillText(axis(val),1,yy+4);
      }
      const sameDay=day(points[0].t.exitTime)===day(points[n-1].t.exitTime);
      const labels=Math.min(n,Math.max(2,Math.floor(width/76)+1));
      ctx.textAlign="center";
      for(let i=0;i<labels;i++){
        const j=Math.round(i*(n-1)/Math.max(1,labels-1)), time=points[j].t.exitTime;
        ctx.fillText(sameDay?clock(time).slice(0,5):shortDate(time),x(j),h-4);
      }
      const tone=v=>v>0?gain:v<0?loss:muted;
      if(mode==="trade"){
        const bw=Math.max(1,Math.min(42,step*.62));
        points.forEach((p,i)=>{
          ctx.fillStyle=tone(p.trade);ctx.globalAlpha=i===selected?1:.72;
          ctx.fillRect(x(i)-bw/2,Math.min(y(p.trade),y(0)),bw,Math.max(1,Math.abs(y(0)-y(p.trade))));
        });
        ctx.globalAlpha=1;
      } else {
        const line=mode==="drawdown"?loss:ink("pulse-line");
        ctx.beginPath();
        points.forEach((p,i)=>{
          if(i)ctx.lineTo(x(i),y(points[i-1][mode]));
          ctx.lineTo(x(i),y(p[mode]));
        });
        ctx.strokeStyle=line;ctx.lineJoin="round";ctx.lineWidth=2.3;ctx.stroke();
        ctx.lineTo(x(n-1),y(0));ctx.lineTo(x(0),y(0));ctx.closePath();
        const wash=ctx.createLinearGradient(0,mode==="drawdown"?b:a,0,mode==="drawdown"?a:b);
        wash.addColorStop(0,line+"39");wash.addColorStop(1,line+"04");ctx.fillStyle=wash;ctx.fill();
        if(step>9)points.forEach((p,i)=>{
          ctx.fillStyle=tone(mode==="drawdown"?p.drawdown:p.trade);ctx.beginPath();ctx.arc(x(i),y(p[mode]),4,0,Math.PI*2);ctx.fill();
        });
      }
      const p=points[selected],xx=x(selected),yy=y(p[mode]);
      ctx.strokeStyle=muted;ctx.setLineDash([3,4]);ctx.lineWidth=1;
      ctx.beginPath();ctx.moveTo(xx,a);ctx.lineTo(xx,b);ctx.stroke();ctx.setLineDash([]);
      ctx.fillStyle=tone(mode==="drawdown"?p.drawdown:p.trade);ctx.strokeStyle=ink("tt-ink");ctx.lineWidth=2;
      ctx.beginPath();ctx.arc(xx,yy,5,0,Math.PI*2);ctx.fill();ctx.stroke();
      const info=[timeLabel(p.t.exitTime)+" МСК",p.t.ticker+" "+rub(p.trade),
        mode!=="trade"?label[mode]+" "+rub(p[mode]):"Комиссия "+rub(p.t.commission,false)].join("  ·  ");
      if(legend.textContent!==info)legend.textContent=info;
      canvas.setAttribute("aria-label",info+". По порядку закрытия. Стрелки выбирают сделку"+(onPick?", Enter открывает её в таблице.":"."));
    }
    function move(i){selected=Math.max(0,Math.min(points.length-1,i));schedule()}
    const pick=e=>{if(points.length&&step)move(Math.round((e.clientX-canvas.getBoundingClientRect().left-offset)/step))};
    canvas.addEventListener("pointermove",e=>{if(e.pointerType==="mouse")pick(e)});
    canvas.addEventListener("click",e=>{pick(e);if(points.length)onPick?.(points[selected].t)});
    canvas.addEventListener("keydown",e=>{
      if(!points.length)return;
      const keys={ArrowLeft:selected-1,ArrowRight:selected+1,Home:0,End:points.length-1};
      if(Object.hasOwn(keys,e.key)){e.preventDefault();move(keys[e.key])}
      if(e.key==="Enter" && onPick){e.preventDefault();onPick(points[selected].t)}
    });
    new ResizeObserver(schedule).observe(canvas);
    return {
      set(items,message="За период нет закрытых сделок"){
        points=items;selected=points.length-1;empty=message;schedule();
      },
      mode(value){if(Object.hasOwn(label,value)){mode=value;schedule()}}
    };
  }
  window.TraderTipSession={report,chart,day,clock,rub,color,timeLabel};
})();
