/* Умные Острова — scenes.js (v9, T605, уточнение владельца 08.11 09:48):
   живые интерактивные вау-сцены уровня «Плазменный шар»/«Вулкан».
   Теперь КАЖДЫЙ урок всех курсов открывается живой canvas-сценой,
   управляемой пальцем: 11 сцен-видов, параметры — из банка тем. */
'use strict';

/* ===== банки эмодзи для сцен по курсам/пакам ===== */
const SCENE_EMO = {
  world: {
    homes: ['🏠', '🪺', '🌳', '🕳️'], chains: ['🦊', '🐰', '🌾', '🦅'], weather: ['☀️', '🌧️', '❄️', '⛈️'],
    seasons: ['🌸', '☀️', '🍂', '❄️'], planets: ['🪐', '🌕', '⭐', '🚀'], plants: ['🌻', '🌳', '🍄', '🌿'],
    sea: ['🐙', '🐠', '🦀', '🐬'], birds: ['🐦', '🦉', '🦜', '🕊️'], forest: ['🦔', '🐿️', '🐻', '🦊'], insects: ['🐝', '🦋', '🐞', '🐜']
  },
  safety: {
    street: ['🚦', '🚸', '🚗', '🛑'], lost: ['🧍', '🗺️', '📞', '👮'], home: ['🔥', '⚡', '🧪', '🚪'],
    hygiene: ['🧼', '🦷', '🛁', '🧴'], animals: ['🐕', '🐈', '🐝', '🐍'], water: ['🌊', '🧊', '🛟', '🚫'], strangers: ['🕵️', '🚪', '📞', '🙋']
  },
  emo: {
    recognize: ['😊', '😢', '😠', '😨'], polite: ['🙏', '👋', '💬', '💝'], share: ['🤝', '🎁', '🧸', '💞'],
    calm: ['🧘', '🌬️', '😌', '💛'], hero: ['🦸', '🐾', '💪', '🌟']
  },
  eco: {
    waste: ['🗑️', '📦', '🥤', '🔋'], habits: ['💡', '💧', '🛍️', '🌿'], birds: ['🐦', '🌾', '🪺', '🌰'], water: ['💧', '🚰', '🦆', '🌱']
  }
};
const SCENE_BAD = ['🌀', '🪨'];
const SCENE_TITLE = {
  pop: 'Поймай правильные! 🫧',
  feed: 'Накорми питомца! 🍽️',
  chase: 'Поймай шустриков! 🦋',
  torch: 'Фонарик-ищейка 🔦',
  grow: 'Вырасти чудо! 🌱',
  weather: 'Машина погоды 🌦️',
  pour: 'Башня из жидкостей 🧴',
  launch: 'Пуск ракеты! 🚀',
  drums: 'Барабаны силы 🥁',
  orb: 'Волшебный шар ✨',
  trace: 'Рисуй светом ✨'
};
const SCENE_FACT = {
  pop: '🫧 Пузырёк лопается, когда тонкая плёнка не выдерживает прокола. Ловя правильные картинки, ты тренируешь внимание и реакцию!',
  feed: '🍎 Каждому живому существу нужна своя еда: белке — орехи, зайцу — морковка. Заботиться и кормить — значит дружить!',
  chase: '🦋 У шустрых зверьков быстрые лапки и острые глаза — так они спасаются от врагов. Твоя реакция тоже тренируется!',
  torch: '🔦 Мы видим предметы, когда свет отражается от них и попадает в глаза. В темноте отражаться нечему — нужен фонарик!',
  grow: '🌱 Из воды и солнечного света растения делают себе еду — это фотосинтез. Поэтому цветок тянется к окну и растёт!',
  weather: '🌦️ Солнце нагревает землю, вода поднимается в облака и падает дождём, а зимой замерзает в снежинки. Погода — это путешествие воды!',
  pour: '🧴 У жидкостей разная плотность: тяжёлые опускаются на дно, лёгкие всплывают. Получаются слои, как в волшебном коктейле!',
  launch: '🚀 Чтобы взлететь, ракета выбрасывает раскалённые газы вниз — а сама летит вверх. Это реактивная тяга!',
  drums: '🥁 Удар заставляет воздух дрожать — рождается звук. Большой барабан дрожит медленно и звучит низко, маленький — высоко!',
  orb: '⚡ Молнии летят к руке, потому что тело проводит электричество лучше воздуха. Заряды всегда тянутся друг к другу!',
  trace: '✨ Свет — самый быстрый в мире: 300 000 километров в секунду! Твой светящийся след — как путь светлячка в ночи.'
};
const SCENE_PLAN = {
  en: ['pop', 'feed', 'chase', 'torch'],
  math: ['pop', 'launch', 'chase', 'orb'],
  world: ['grow', 'feed', 'weather', 'torch', 'pour', 'launch'],
  reading: ['torch', 'trace', 'pop', 'feed'],
  art: ['trace', 'orb', 'pour'],
  music: ['drums', 'orb'],
  body: ['drums', 'chase'],
  safety: ['torch', 'pop', 'weather'],
  emo: ['feed', 'trace', 'drums'],
  eco: ['grow', 'pour', 'pop'],
  code: ['launch', 'torch', 'chase']
};
function sceneBank(cid, tp) {
  if (cid === 'en' && PACKS.en[tp.pack]) return Array.from(new Set(PACKS.en[tp.pack].map(function (w) { return w.e; })));
  if (cid === 'math' && Array.isArray(tp.x) && tp.x.length) return tp.x;
  const bank = (SCENE_EMO[cid] && SCENE_EMO[cid][tp.pack]) || COURSE_EMO[cid] || ['⭐'];
  return bank;
}
/* шаг-сцена: у каждого урока свой вид сцены и свои параметры (детерминированно) */
function sceneFor(cid, tp, i, R) {
  const plan = SCENE_PLAN[cid] || ['orb', 'pop'];
  const kind = plan[(unitSalt(tp.t) + i * 3) % plan.length];
  const bank = sceneBank(cid, tp);
  const s = { kind: kind, title: SCENE_TITLE[kind] || 'Поиграем! ✨', fact: SCENE_FACT[kind] || '', lessonTitle: tp.t };
  if (kind === 'pop') {
    s.good = pickN(R, bank, Math.min(3, bank.length));
    s.bad = SCENE_BAD;
    s.need = 6;
  } else if (kind === 'feed') {
    s.creature = bank[0];
    s.foods = pickN(R, ['🍎', '🍪', '🍓', '🥕', '🐟', '🌽', '🍯', '🌰'], 3);
    s.need = 3;
  } else if (kind === 'chase') {
    s.prey = pickN(R, bank, Math.min(3, bank.length));
    s.need = 3;
  } else if (kind === 'torch') {
    s.hidden = (cid === 'reading') ? pickN(R, PACKS.read.letters, 4) : pickN(R, bank, Math.min(4, bank.length));
    s.need = 4;
  } else if (kind === 'grow') {
    s.stages = (cid === 'world' || cid === 'eco') ? ['🌱', '🌿', '🪴', '🌳', '🌻'] : ['🥚', '🐣', '🐤', '🐥', '🦜'];
  } else if (kind === 'weather') {
    s.mode = unitSalt(tp.t) % 4;
  } else if (kind === 'pour') {
    s.liquids = [
      { e: '🍯', name: 'Мёд', color: '#e8a33d' },
      { e: '💧', name: 'Вода', color: '#4aa3e8' },
      { e: '🫗', name: 'Масло', color: '#f2d16b' }
    ];
  } else if (kind === 'drums') {
    s.pads = (cid === 'music') ? ['🥁', '🎹', '🎺', '🎸'] : (cid === 'body') ? ['👏', '🦶', '🖐️', '💪'] : (cid === 'emo') ? ['😌', '💗', '🌬️', '⭐'] : ['🔵', '🟢', '🟡', '🔴'];
    s.need = 8;
  } else if (kind === 'orb') {
    s.hue = unitSalt(tp.t) % 360;
  } else if (kind === 'trace') {
    s.hue = unitSalt(tp.t + 'c') % 360;
  }
  return { tpl: 'scene', scene: s, weight: 3, lessonTitle: tp.t };
}

/* ===== рендер сцены: каркас как у симуляций ===== */
TEMPLATES.scene = function (stage, step, ctx) {
  simToken++;
  const my = simToken;
  const S = step.scene || { kind: 'orb' };
  let taps = 0, finished = false;
  const st = function (h) { if (simToken === my) stage.innerHTML = h; };
  function loop(draw) { (function f() { if (simToken !== my || player.closed) return; draw(); requestAnimationFrame(f); })(); }
  const pos = (cv2, W, H) => e => { const r = cv2.getBoundingClientRect(); const p = e.touches ? e.touches[0] : e; return { x: (p.clientX - r.left) * (W / r.width), y: (p.clientY - r.top) * (H / r.height) }; };
  const finish = function () { if (!finished) { finished = true; ctx.onRound(true); ctx.onDone(); } };
  const revealDone = function () { const b = $('#sdone'); if (b) b.style.display = ''; };
  const bump = function () { taps++; if (taps >= 2) revealDone(); };
  setTimeout(function () { if (simToken === my && !finished) revealDone(); }, 20000);
  const W = 640, H = 430;
  const burst = function (x, y, cols) {
    const cvE = $('#cv'); if (!cvE) return;
    const r = cvE.getBoundingClientRect(); const k = r.width / W;
    for (let j = 0; j < 14; j++) {
      const a = Math.PI * 2 * j / 14, sp = 2 + Math.random() * 3;
      fxs.push({ kind: 'spark', x: r.left + x * k, y: r.top + y * k, vx: Math.cos(a) * sp, vy: Math.sin(a) * sp, s: 4 + Math.random() * 4, c: cols[j % cols.length], rot: 0, vr: 0, grav: 0.06, life: 50 });
    }
  };
  st('<div class="task-title">' + (S.title || 'Поиграем! ✨') + '</div>' +
    '<canvas id="cv" class="sim" width="640" height="430"></canvas>' +
    '<div class="feedback-banner" id="fb"></div><div id="sx"></div>' +
    '<div class="sim-btns" style="justify-content:center">' +
    '<button class="big-btn" id="sfact">💡 Почему так?</button>' +
    '<button class="big-btn green" id="sdone" style="display:none">Поиграл(а)! ✅</button></div>' +
    '<div class="fact-box" id="fbox" style="display:none">' + (S.fact || '') + '</div>');
  $('#sfact').onclick = function () { const f = $('#fbox'); if (f) f.style.display = f.style.display === 'block' ? 'none' : 'block'; sndTap(); };
  $('#sdone').onclick = function () { sndTap(); finish(); };
  const cv = $('#cv'), g = cv.getContext('2d');
  stage.dataset.scene = S.kind;

  /* ---- 1. POP: поймай правильные пузырьки ---- */
  if (S.kind === 'pop') {
    const good = S.good || ['⭐'], bad = S.bad || ['🌀'];
    const rnd = function (a) { return a[Math.floor(Math.random() * a.length)]; };
    let caught = 0; const need = S.need || 6;
    const mk = function () { const isGood = Math.random() < 0.6; return { x: 50 + Math.random() * (W - 100), y: H + 30 + Math.random() * 160, vy: -(0.8 + Math.random() * 1.2), e: isGood ? rnd(good) : rnd(bad), good: isGood, wob: Math.random() * 7, pop: 0 }; };
    const items = [];
    for (let k = 0; k < 9; k++) { const it = mk(); it.y = 30 + Math.random() * (H - 60); items.push(it); }
    cv.addEventListener('pointerdown', function (e) {
      const p = pos(cv, W, H)(e); bump();
      for (const it of items) {
        if (it.pop) continue;
        if (Math.abs(it.x - p.x) < 44 && Math.abs(it.y - p.y) < 44) {
          if (it.good) {
            it.pop = 1; caught++; sndOk(); burst(it.x, it.y, ['#ffd93b', '#ff6b6b', '#00cec9']);
            $('#fb').textContent = 'Поймано: ' + caught + ' / ' + need;
            if (caught >= need) { sndWow(); confetti(40); $('#fb').textContent = 'Ура! Все пойманы! 🎉'; revealDone(); }
          } else { it.wob += 3; sndNo(); $('#fb').textContent = 'Ой, это не то! Лови правильные 🙂'; }
          break;
        }
      }
    });
    loop(function () {
      g.fillStyle = '#0f1e3d'; g.fillRect(0, 0, W, H);
      for (const it of items) {
        if (it.pop) { it.pop += 0.12; if (it.pop > 2.4) Object.assign(it, mk()); continue; }
        it.y += it.vy; it.wob += 0.05; it.x += Math.sin(it.wob) * 0.8;
        if (it.y < -40) Object.assign(it, mk());
        const rr = 30 + Math.sin(it.wob * 2) * 2;
        g.beginPath(); g.arc(it.x, it.y, rr, 0, 7);
        g.fillStyle = it.good ? 'rgba(255,255,255,.14)' : 'rgba(120,130,160,.12)'; g.fill();
        g.strokeStyle = it.good ? 'rgba(255,255,255,.45)' : 'rgba(150,160,190,.3)'; g.lineWidth = 2; g.stroke();
        g.font = '30px sans-serif'; g.textAlign = 'center'; g.textBaseline = 'middle';
        g.fillText(it.e, it.x, it.y);
      }
      g.textBaseline = 'alphabetic';
      g.fillStyle = 'rgba(255,255,255,.85)'; g.font = '600 16px sans-serif'; g.textAlign = 'left';
      g.fillText('Поймано: ' + caught + ' / ' + need, 16, 28);
    });
  }

  /* ---- 2. GROW: вырасти чудо (поливай) ---- */
  else if (S.kind === 'grow') {
    const stages = S.stages || ['🌱', '🌿', '🪴', '🌳', '🌻'];
    let si = 0, pts = 0;
    const sx = $('#sx');
    sx.innerHTML = '<button class="big-btn purple" id="water">💧 Полить!</button>';
    $('#water').onclick = function () {
      bump(); pts++; sndTap();
      if (pts >= 2 && si < stages.length - 1) {
        si++; pts = 0; sndOk();
        burst(W / 2, H / 2, ['#7bed9f', '#ffd93b', '#2ecc71']);
        if (si === stages.length - 1) { sndWow(); confetti(50); fxEmojiRain('🌸', 10); $('#fb').textContent = 'Чудо выросло! 🌻'; revealDone(); }
        else $('#fb').textContent = 'Растёт! Стадия ' + (si + 1) + ' из ' + stages.length;
      } else if (si < stages.length - 1) $('#fb').textContent = 'Поливай ещё — растению нужна вода!';
    };
    let t = 0;
    loop(function () {
      t += 0.016;
      const grad = g.createLinearGradient(0, 0, 0, H);
      grad.addColorStop(0, '#7ec8f7'); grad.addColorStop(1, '#d9f2ff');
      g.fillStyle = grad; g.fillRect(0, 0, W, H);
      g.save(); g.translate(W - 90, 80); g.rotate(t * 0.3);
      g.fillStyle = '#ffdf5e';
      for (let k = 0; k < 10; k++) { g.rotate(Math.PI / 5); g.fillRect(46, -5, 22, 10); }
      g.restore();
      g.beginPath(); g.arc(W - 90, 80, 40, 0, 7); g.fillStyle = '#ffcf3b'; g.fill();
      g.fillStyle = '#8d6e63'; g.fillRect(0, H - 70, W, 70);
      const gs = 120 + si * 26;
      g.font = gs + 'px sans-serif'; g.textAlign = 'center';
      g.fillText(stages[si], W / 2, H - 84 + gs * 0.32);
      g.fillStyle = 'rgba(74,163,232,.8)';
      for (let k = 0; k < pts * 3; k++) { g.beginPath(); g.arc(W / 2 - 60 + ((k * 53) % 120), H - 58 - ((t * 90 + k * 37) % 46), 4, 0, 7); g.fill(); }
    });
  }

  /* ---- 3. ORB: волшебный шар (как плазменный) ---- */
  else if (S.kind === 'orb') {
    const hue = S.hue || 265;
    const P = { touch: null, t: 0, power: 0 };
    const sx = $('#sx');
    sx.innerHTML = '<button class="big-btn purple" id="pow">Разогнать! 💥</button>';
    $('#pow').onclick = function () {
      bump(); P.power = 1; sndWow();
      burst(W / 2, H / 2, ['hsl(' + hue + ',100%,70%)', '#ffffff', '#ffd93b']);
      setTimeout(function () { P.power = 0; }, 3000);
    };
    const onMove = function (e) { e.preventDefault(); P.touch = pos(cv, W, H)(e); bump(); };
    cv.addEventListener('pointermove', onMove);
    cv.addEventListener('pointerdown', onMove);
    cv.addEventListener('pointerup', function () { P.touch = null; });
    cv.addEventListener('pointerleave', function () { P.touch = null; });
    loop(function () {
      P.t += 0.016;
      const cx = W / 2, cy = H / 2, R0 = 165;
      g.fillStyle = '#141a3d'; g.fillRect(0, 0, W, H);
      let tx, ty;
      if (P.touch) { tx = P.touch.x; ty = P.touch.y; }
      else { tx = cx + Math.sin(P.t * 1.3) * R0 * 0.6; ty = cy + Math.cos(P.t * 1.7) * R0 * 0.55; }
      const n = P.power ? 9 : 5;
      for (let b = 0; b < n; b++) {
        const ang = b * (Math.PI * 2 / n) + P.t * 0.5;
        const ex = tx + Math.cos(ang) * (8 + Math.random() * 20), ey = ty + Math.sin(ang) * (8 + Math.random() * 20);
        g.beginPath(); g.moveTo(cx, cy);
        for (let s2 = 1; s2 <= 12; s2++) {
          const t2 = s2 / 12;
          g.lineTo(cx + (tx - cx) * t2 + (s2 < 12 ? (Math.random() - 0.5) * 40 * (1 - t2 * 0.4) : 0), cy + (ty - cy) * t2 + (s2 < 12 ? (Math.random() - 0.5) * 40 * (1 - t2 * 0.4) : 0));
        }
        g.strokeStyle = 'hsla(' + (hue + Math.random() * 50) + ',100%,72%,.9)';
        g.lineWidth = 1.6 + Math.random() * 1.4;
        g.shadowColor = 'hsla(' + hue + ',100%,65%,.95)'; g.shadowBlur = 12;
        g.stroke(); g.shadowBlur = 0;
      }
      g.beginPath(); g.arc(tx, ty, 14, 0, 7); g.fillStyle = 'hsla(' + hue + ',100%,80%,.5)'; g.fill();
      g.beginPath(); g.arc(cx, cy, 18, 0, 7);
      const eg = g.createRadialGradient(cx, cy, 2, cx, cy, 18);
      eg.addColorStop(0, '#fff'); eg.addColorStop(1, 'hsl(' + hue + ',100%,55%)');
      g.fillStyle = eg; g.shadowColor = 'hsl(' + hue + ',100%,60%)'; g.shadowBlur = 22; g.fill(); g.shadowBlur = 0;
    });
  }

  /* ---- 4. POUR: башня из жидкостей (плотность) ---- */
  else if (S.kind === 'pour') {
    const LIQ = S.liquids;
    const P = { added: [] };
    const sx = $('#sx');
    sx.innerHTML = LIQ.map(function (l, k) {
      return '<button class="opt" data-k="' + k + '" style="width:120px;flex-direction:column"><span class="o-emoji">' + l.e + '</span><span>' + l.name + '</span></button>';
    }).join('');
    sx.style.display = 'flex'; sx.style.gap = '10px'; sx.style.justifyContent = 'center';
    sx.querySelectorAll('.opt').forEach(function (b) {
      b.onclick = function () {
        const k = +b.dataset.k;
        for (const a of P.added) if (a.k === k) return;
        bump(); P.added.push({ k: k, y: -40 }); b.classList.add('used'); sndTap();
        const n = P.added.length;
        if (n === LIQ.length) { sndWow(); confetti(40); $('#fb').textContent = 'Три слоя! Тяжёлое внизу, лёгкое сверху 🚀'; revealDone(); }
        else $('#fb').textContent = 'Налито ' + n + ' из ' + LIQ.length + '. Продолжай!';
      };
    });
    const bx = W / 2, bw = 170, top = 56, bh = 310;
    loop(function () {
      g.fillStyle = '#151a38'; g.fillRect(0, 0, W, H);
      const placed = P.added.slice().sort(function (a, b) { return a.k - b.k; });
      const layerH = bh / LIQ.length;
      placed.forEach(function (l, idx) {
        const targetY = top + bh - (idx + 1) * layerH;
        l.y += (targetY - l.y) * 0.07;
        const li = LIQ[l.k];
        g.fillStyle = li.color; g.globalAlpha = 0.92;
        g.fillRect(bx - bw / 2, l.y, bw, Math.min(layerH + 2, top + bh - l.y));
        g.globalAlpha = 1;
        g.font = '30px sans-serif'; g.textAlign = 'center';
        g.fillText(li.e, bx - bw / 2 + 28, l.y + layerH / 2 + 10);
      });
      g.strokeStyle = 'rgba(255,255,255,.35)'; g.lineWidth = 5;
      g.strokeRect(bx - bw / 2, top, bw, bh);
      if (!P.added.length) {
        g.fillStyle = 'rgba(255,255,255,.7)'; g.font = '600 16px sans-serif'; g.textAlign = 'center';
        g.fillText('Нажимай жидкости по очереди!', bx, top + bh / 2);
      }
    });
  }

  /* ---- 5. LAUNCH: заряжай и пускай ракету ---- */
  else if (S.kind === 'launch') {
    let charge = 0, flying = false, flew = false, ry = 0;
    const sx = $('#sx');
    sx.innerHTML = '<button class="big-btn purple" id="ign">Заряжай! 🔋</button>';
    $('#ign').onclick = function () {
      bump();
      if (flying) return;
      charge++;
      beep(300 + charge * 120, 0.12, 'square', 0.14);
      if (charge >= 3) { flying = true; sndWow(); $('#ign').style.display = 'none'; $('#fb').textContent = 'ПУСК!!! 🚀'; }
      else $('#fb').textContent = 'Заряд: ' + charge + ' из 3 — жми ещё!';
    };
    loop(function () {
      g.fillStyle = '#0d1233'; g.fillRect(0, 0, W, H);
      const now = performance.now();
      for (let k = 0; k < 40; k++) {
        g.globalAlpha = 0.25 + 0.5 * Math.abs(Math.sin(k * 3 + now / 800));
        g.fillStyle = '#fff'; g.fillRect((k * 173) % W, (k * 97) % (H - 80), 2, 2);
      }
      g.globalAlpha = 1;
      g.fillStyle = '#2b2f55'; g.fillRect(0, H - 46, W, 46);
      if (!flying) {
        g.font = '110px sans-serif'; g.textAlign = 'center'; g.textBaseline = 'alphabetic';
        g.fillText('🚀', W / 2, H - 70);
        if (charge > 0) {
          g.fillStyle = '#232a52'; g.fillRect(W / 2 - 120, 40, 240, 22);
          g.fillStyle = '#ffd93b'; g.fillRect(W / 2 - 120, 40, 240 * (charge / 3), 22);
          g.strokeStyle = '#fff'; g.lineWidth = 2; g.strokeRect(W / 2 - 120, 40, 240, 22);
          g.fillStyle = '#fff'; g.font = '900 60px sans-serif';
          g.fillText(String(4 - charge), W / 2, 150);
        }
      } else {
        ry += 6.5;
        const py = H - 70 - ry;
        for (let k = 0; k < 6; k++) {
          g.fillStyle = k % 2 ? 'rgba(255,180,60,.9)' : 'rgba(255,90,40,.8)';
          g.beginPath(); g.arc(W / 2 + (Math.random() - 0.5) * 16, py + 78 + Math.random() * 30, 8 + Math.random() * 8, 0, 7); g.fill();
        }
        g.font = '110px sans-serif'; g.textAlign = 'center';
        g.fillText('🚀', W / 2, py);
        if (py < -120 && !flew) { flew = true; sndFanfare(); confetti(60); fxStarShower(16); $('#fb').textContent = 'Ракета в космосе! 🌟'; revealDone(); }
      }
    });
  }

  /* ---- 6. TORCH: фонарик-ищейка ---- */
  else if (S.kind === 'torch') {
    const hidden = (S.hidden || ['⭐', '🌙', '🔑', '💍']).map(function (e, k) {
      return { e: e, x: 110 + (k % 2) * (W - 220) + (k > 1 ? 50 : -50), y: k < 2 ? 115 : 300, found: false };
    });
    let found = 0;
    const P = { x: W / 2, y: H / 2 };
    const onDown = function (e) {
      e.preventDefault();
      const p = pos(cv, W, H)(e);
      P.x = p.x; P.y = p.y; bump();
      for (const h2 of hidden) {
        if (!h2.found && Math.hypot(h2.x - p.x, h2.y - p.y) < 72) {
          h2.found = true; found++; sndOk();
          burst(h2.x, h2.y, ['#ffd93b', '#ffffff', '#ff9d2e']);
          $('#fb').textContent = 'Найдено ' + found + ' из ' + hidden.length;
          if (found >= hidden.length) { sndWow(); confetti(40); $('#fb').textContent = 'Все находки найдены! 🔦✨'; revealDone(); }
        }
      }
    };
    const onMove = function (e) { e.preventDefault(); const p = pos(cv, W, H)(e); P.x = p.x; P.y = p.y; bump(); };
    cv.addEventListener('pointerdown', onDown);
    cv.addEventListener('pointermove', onMove);
    loop(function () {
      g.fillStyle = '#05060f'; g.fillRect(0, 0, W, H);
      const lg = g.createRadialGradient(P.x, P.y, 10, P.x, P.y, 120);
      lg.addColorStop(0, 'rgba(255,240,180,.32)'); lg.addColorStop(1, 'rgba(255,240,180,0)');
      g.beginPath(); g.arc(P.x, P.y, 120, 0, 7); g.fillStyle = lg; g.fill();
      for (const h2 of hidden) {
        const d = Math.hypot(h2.x - P.x, h2.y - P.y);
        const a = h2.found ? 1 : Math.max(0, 1 - d / 110);
        if (a <= 0) continue;
        g.globalAlpha = a; g.font = '54px sans-serif'; g.textAlign = 'center';
        g.fillText(h2.e, h2.x, h2.y);
        g.globalAlpha = 1;
        if (h2.found) { g.font = '26px sans-serif'; g.fillText('✅', h2.x + 34, h2.y - 26); }
      }
      g.fillStyle = 'rgba(255,255,255,.55)'; g.font = '600 15px sans-serif'; g.textAlign = 'left';
      g.fillText('Води фонариком и нажимай на находки!', 16, 28);
    });
  }

  /* ---- 7. WEATHER: машина погоды ---- */
  else if (S.kind === 'weather') {
    const MODES = [
      { e: '☀️', name: 'Солнце' }, { e: '🌧️', name: 'Дождь' },
      { e: '❄️', name: 'Снег' }, { e: '💨', name: 'Ветер' }
    ];
    let mode = S.mode || 0;
    const seen = {}; seen[mode] = true;
    const drops = [];
    for (let k = 0; k < 60; k++) drops.push({ x: Math.random() * W, y: Math.random() * H, v: 2 + Math.random() * 3, s: 2 + Math.random() * 3, c: k % 3 });
    const sx = $('#sx');
    sx.innerHTML = MODES.map(function (m2, k) {
      return '<button class="opt' + (k === mode ? ' right' : '') + '" data-k="' + k + '"><span class="o-emoji">' + m2.e + '</span><span>' + m2.name + '</span></button>';
    }).join('');
    sx.style.display = 'flex'; sx.style.gap = '8px'; sx.style.justifyContent = 'center';
    sx.querySelectorAll('.opt').forEach(function (b) {
      b.onclick = function () {
        mode = +b.dataset.k; bump(); sndTap();
        sx.querySelectorAll('.opt').forEach(function (x) { x.classList.remove('right'); });
        b.classList.add('right');
        seen[mode] = true;
        if (Object.keys(seen).length >= 3) { sndWow(); confetti(35); $('#fb').textContent = 'Ты управляешь погодой! 🌦️'; revealDone(); }
        else $('#fb').textContent = 'Погода: ' + MODES[mode].name + '. Попробуй другую!';
      };
    });
    loop(function () {
      const skies = ['#7ec8f7', '#5b6a8c', '#cfe4f5', '#9fb8c8'];
      g.fillStyle = skies[mode]; g.fillRect(0, 0, W, H);
      const t = performance.now() / 1000;
      if (mode === 0) {
        g.save(); g.translate(W - 100, 90); g.rotate(t * 0.4);
        g.fillStyle = '#ffdf5e';
        for (let k = 0; k < 12; k++) { g.rotate(Math.PI / 6); g.fillRect(50, -6, 26, 12); }
        g.restore();
        g.beginPath(); g.arc(W - 100, 90, 44, 0, 7); g.fillStyle = '#ffc93b'; g.fill();
      } else if (mode === 1) {
        g.fillStyle = 'rgba(74,163,232,.8)';
        for (const d2 of drops) { d2.y += d2.v; if (d2.y > H) { d2.y = -10; d2.x = Math.random() * W; } g.fillRect(d2.x, d2.y, 3, 10 + d2.s * 2); }
      } else if (mode === 2) {
        g.fillStyle = '#fff';
        for (const d2 of drops) { d2.y += d2.v * 0.4; d2.x += Math.sin(d2.y / 60) * 0.6; if (d2.y > H) { d2.y = -10; d2.x = Math.random() * W; } g.beginPath(); g.arc(d2.x, d2.y, d2.s + 1, 0, 7); g.fill(); }
      } else {
        g.font = '30px sans-serif'; g.textAlign = 'center';
        for (const d2 of drops) {
          d2.x += d2.v * 1.4; d2.y += Math.sin(d2.x / 60) * 1.2;
          if (d2.x > W + 30) { d2.x = -30; d2.y = Math.random() * H; }
          g.fillText(['🍃', '🍂', '🌿'][d2.c], d2.x, d2.y);
        }
      }
      g.fillStyle = '#7a5c50'; g.fillRect(0, H - 50, W, 50);
      g.fillStyle = '#2e7d4f'; g.fillRect(0, H - 50, W, 16);
    });
  }

  /* ---- 8. DRUMS: барабаны силы ---- */
  else if (S.kind === 'drums') {
    const pads = S.pads || ['🔵', '🟢', '🟡', '🔴'];
    const freqs = [220, 330, 440, 550];
    const hit = [0, 0, 0, 0];
    let hits = 0; const need = S.need || 8;
    const PW = 128, gap = (W - 4 * PW) / 5, py = H / 2 - 74;
    const padX = function (k) { return gap + k * (PW + gap); };
    cv.addEventListener('pointerdown', function (e) {
      const p = pos(cv, W, H)(e); bump();
      for (let k = 0; k < 4; k++) {
        if (p.x > padX(k) && p.x < padX(k) + PW && p.y > py && p.y < py + PW) {
          hit[k] = 1; hits++;
          beep(freqs[k], 0.18, k % 2 ? 'triangle' : 'square', 0.18);
          setTimeout(function () { hit[k] = 0; }, 180);
          $('#fb').textContent = 'Битов: ' + hits + ' из ' + need;
          if (hits >= need) { sndWow(); confetti(40); $('#fb').textContent = 'Отличный бит! 🥁🎉'; revealDone(); }
          break;
        }
      }
    });
    loop(function () {
      g.fillStyle = '#1b1e3d'; g.fillRect(0, 0, W, H);
      for (let k = 0; k < 4; k++) {
        g.fillStyle = hit[k] ? 'hsla(' + (k * 70 + 20) + ',85%,62%,.95)' : 'rgba(255,255,255,.12)';
        g.fillRect(padX(k), py, PW, PW);
        g.strokeStyle = hit[k] ? '#fff' : 'rgba(255,255,255,.4)'; g.lineWidth = 3;
        g.strokeRect(padX(k), py, PW, PW);
        g.font = '60px sans-serif'; g.textAlign = 'center'; g.textBaseline = 'middle';
        g.fillText(pads[k], padX(k) + PW / 2, py + PW / 2);
      }
      g.textBaseline = 'alphabetic';
      g.fillStyle = 'rgba(255,255,255,.85)'; g.font = '600 16px sans-serif'; g.textAlign = 'left';
      g.fillText('Битов: ' + hits + ' / ' + need, 16, 28);
    });
  }

  /* ---- 9. TRACE: рисуй светом ---- */
  else if (S.kind === 'trace') {
    const hue = S.hue || 190;
    let down = false, len = 0, lx = 0, ly = 0;
    const need = 1400;
    const path = [];
    const onDown = function (e) { e.preventDefault(); down = true; const p = pos(cv, W, H)(e); lx = p.x; ly = p.y; bump(); };
    const onMove = function (e) {
      if (!down) return; e.preventDefault();
      const p = pos(cv, W, H)(e);
      if (len >= 0) {
        len += Math.hypot(p.x - lx, p.y - ly);
        path.push({ x: p.x, y: p.y, a: 1 });
        if (path.length > 90) path.shift();
        bump();
        if (len >= need) { len = -1000000; sndWow(); confetti(50); $('#fb').textContent = 'Световой шедевр готов! ✨'; revealDone(); }
      }
      lx = p.x; ly = p.y;
    };
    const onUp = function () { down = false; };
    cv.addEventListener('pointerdown', onDown);
    cv.addEventListener('pointermove', onMove);
    cv.addEventListener('pointerup', onUp);
    cv.addEventListener('pointerleave', onUp);
    loop(function () {
      g.fillStyle = '#0a0c22'; g.fillRect(0, 0, W, H);
      g.lineCap = 'round';
      for (let k = 1; k < path.length; k++) {
        const a = Math.max(0, path[k].a);
        path[k].a -= 0.006;
        g.strokeStyle = 'hsla(' + (hue + k * 2) + ',100%,65%,' + a + ')';
        g.lineWidth = 8 * a + 2;
        g.shadowColor = 'hsla(' + hue + ',100%,70%,.9)'; g.shadowBlur = 14 * a;
        g.beginPath(); g.moveTo(path[k - 1].x, path[k - 1].y); g.lineTo(path[k].x, path[k].y); g.stroke();
      }
      g.shadowBlur = 0;
      if (len >= 0) {
        g.fillStyle = 'rgba(255,255,255,.55)'; g.font = '600 15px sans-serif'; g.textAlign = 'left';
        g.fillText('Рисуй пальцем! Шкала: ' + Math.min(100, Math.round(len / need * 100)) + '%', 16, 28);
        g.fillStyle = 'rgba(255,255,255,.25)'; g.fillRect(16, 38, 300, 8);
        g.fillStyle = 'hsl(' + hue + ',100%,65%)'; g.fillRect(16, 38, 300 * Math.min(1, len / need), 8);
      }
    });
  }

  /* ---- 10. FEED: накорми питомца ---- */
  else if (S.kind === 'feed') {
    const creature = S.creature || '🐻';
    const foods = S.foods || ['🍎', '🍪', '🍓'];
    let fed = 0; const need = S.need || 3;
    const meals = [], hearts = [];
    let bounce = 0;
    const sx = $('#sx');
    sx.innerHTML = foods.map(function (f, k) {
      return '<button class="opt" data-k="' + k + '" style="width:110px"><span class="o-emoji">' + f + '</span></button>';
    }).join('');
    sx.style.display = 'flex'; sx.style.gap = '10px'; sx.style.justifyContent = 'center';
    sx.querySelectorAll('.opt').forEach(function (b) {
      b.onclick = function () {
        bump();
        meals.push({ x: W / 2 + (Math.random() - 0.5) * 240, y: H - 24, e: foods[+b.dataset.k] });
        b.disabled = true; sndTap();
      };
    });
    loop(function () {
      bounce = Math.max(0, bounce - 0.05);
      g.fillStyle = '#204038'; g.fillRect(0, 0, W, H);
      g.fillStyle = '#2a5a4a'; g.fillRect(0, H - 60, W, 60);
      const jump = Math.sin(bounce * Math.PI) * -26;
      const cs = 130 + fed * 14;
      g.font = cs + 'px sans-serif'; g.textAlign = 'center'; g.textBaseline = 'alphabetic';
      g.fillText(creature, W / 2, H / 2 + 40 + cs * 0.3 + jump);
      for (let k = meals.length - 1; k >= 0; k--) {
        const m2 = meals[k];
        m2.x += (W / 2 - m2.x) * 0.12; m2.y += (H / 2 - m2.y) * 0.12;
        g.font = '44px sans-serif';
        g.fillText(m2.e, m2.x, m2.y);
        if (Math.hypot(m2.x - W / 2, m2.y - H / 2) < 30) {
          meals.splice(k, 1); fed++; bounce = 1; sndOk();
          for (let j = 0; j < 5; j++) hearts.push({ x: W / 2 + (Math.random() - 0.5) * 100, y: H / 2 - 30 });
          burst(W / 2, H / 2, ['#ff6b6b', '#ffd93b', '#fd79a8']);
          $('#fb').textContent = 'Няма! Сытость: ' + fed + ' из ' + need;
          if (fed >= need) { sndWow(); confetti(45); $('#fb').textContent = 'Питомец доволен и подрос! 💛'; revealDone(); }
        }
      }
      for (let k = hearts.length - 1; k >= 0; k--) {
        const h3 = hearts[k]; h3.y -= 1.5;
        g.globalAlpha = Math.max(0, h3.y / (H / 2));
        g.font = '26px sans-serif';
        g.fillText('💗', h3.x, h3.y);
        g.globalAlpha = 1;
        if (h3.y < 40) hearts.splice(k, 1);
      }
    });
  }

  /* ---- 11. CHASE: поймай шустриков ---- */
  else if (S.kind === 'chase') {
    const preyE = S.prey || ['🦋'];
    const bugs = [];
    for (let k = 0; k < 5; k++) bugs.push({ x: 80 + Math.random() * (W - 160), y: 80 + Math.random() * (H - 160), vx: (Math.random() - 0.5) * 5, vy: (Math.random() - 0.5) * 5, e: preyE[k % preyE.length], gone: false });
    let caught = 0; const need = S.need || 3;
    cv.addEventListener('pointerdown', function (e) {
      const p = pos(cv, W, H)(e); bump();
      for (const b of bugs) {
        if (!b.gone && Math.hypot(b.x - p.x, b.y - p.y) < 48) {
          b.gone = true; caught++; sndOk();
          burst(b.x, b.y, ['#ffd93b', '#6c5ce7', '#00cec9']);
          $('#fb').textContent = 'Поймано: ' + caught + ' / ' + need;
          if (caught >= need) { sndWow(); confetti(40); $('#fb').textContent = 'Все пойманы — какая реакция! 🏆'; revealDone(); }
          break;
        }
      }
    });
    loop(function () {
      g.fillStyle = '#123a2c'; g.fillRect(0, 0, W, H);
      g.fillStyle = '#0f2f24';
      for (let k = 0; k < 8; k++) g.fillRect(0, H - 30 + (k % 2) * 8, W, 4);
      for (const b of bugs) {
        if (b.gone) continue;
        if (Math.random() < 0.04) { b.vx = (Math.random() - 0.5) * 7; b.vy = (Math.random() - 0.5) * 7; }
        b.x += b.vx; b.y += b.vy;
        if (b.x < 40 || b.x > W - 40) { b.vx *= -1; b.x = Math.max(40, Math.min(W - 40, b.x)); }
        if (b.y < 40 || b.y > H - 40) { b.vy *= -1; b.y = Math.max(40, Math.min(H - 40, b.y)); }
        g.font = '52px sans-serif'; g.textAlign = 'center'; g.textBaseline = 'middle';
        g.fillText(b.e, b.x, b.y);
      }
      g.textBaseline = 'alphabetic';
      g.fillStyle = 'rgba(255,255,255,.6)'; g.font = '600 16px sans-serif'; g.textAlign = 'left';
      g.fillText('Поймано: ' + caught + ' / ' + need, 16, 28);
    });
  }
};

/* ===== автотест (?auto=1): драйвер кликает сцену и шаги, ошибки — в title ===== */
if (typeof location !== 'undefined' && location.search.indexOf('auto=1') >= 0) {
  window.onerror = function (m) { document.title = 'JSERR: ' + m; return false; };
  addEventListener('load', function () {
    let guard = 0;
    const iv = setInterval(function () {
      guard++;
      if (guard > 80 || player.closed) { clearInterval(iv); return; }
      try {
        const sd = $('#sdone');
        if (sd && sd.style.display !== 'none') { sd.click(); return; }
        const cv2 = $('#cv');
        if (cv2 && guard % 3 !== 0) {
          const r = cv2.getBoundingClientRect();
          const x = r.left + r.width * (0.25 + Math.random() * 0.5), y = r.top + r.height * (0.25 + Math.random() * 0.5);
          const ev = { clientX: x, clientY: y, bubbles: true, pointerId: 1 };
          try { cv2.dispatchEvent(new PointerEvent('pointerdown', ev)); } catch (e1) {}
          try { cv2.dispatchEvent(new PointerEvent('pointerup', ev)); } catch (e2) {}
          return;
        }
        const btns = $$('#stage button');
        if (btns.length) btns[Math.floor(Math.random() * btns.length)].click();
      } catch (e3) { document.title = 'JSERR2: ' + e3.message; }
    }, 650);
  });
}
