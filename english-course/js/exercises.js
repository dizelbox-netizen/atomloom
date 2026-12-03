// exercises.js — интерактивные упражнения: choice, gap, match, order, type, listen

const FEEDBACK_OK = ['Верно!', 'Отлично!', 'Правильно!', 'Точно так! 👍', 'Идеально!'];
const FEEDBACK_BAD = ['Не совсем — правильный ответ ниже.', 'Ошибка, попробуй запомнить.', 'Мимо, но это нормально 🙂'];

function esc(s) {
  return String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}
const pick = arr => arr[Math.floor(Math.random() * arr.length)];

export function renderExercise(ex, container, { speak, onDone, showRu }) {
  container.innerHTML = '';
  const block = document.createElement('div');
  block.className = 'ex-block';
  const feedback = document.createElement('div');
  feedback.className = 'ex-feedback';
  const actions = document.createElement('div');
  actions.className = 'ex-actions';
  let answered = false;

  function finish(correct) {
    if (answered) return;
    answered = true;
    feedback.textContent = correct ? pick(FEEDBACK_OK) : pick(FEEDBACK_BAD);
    feedback.className = 'ex-feedback ' + (correct ? 'ok' : 'bad');
    onDone(correct);
  }

  const promptEl = document.createElement('div');
  promptEl.className = 'ex-prompt';
  promptEl.innerHTML = esc(ex.prompt);
  block.appendChild(promptEl);

  switch (ex.type) {
    case 'choice': {
      const opts = document.createElement('div');
      opts.className = 'opts';
      ex.options.forEach((opt, i) => {
        const b = document.createElement('button');
        b.className = 'opt';
        b.textContent = opt;
        b.onclick = () => {
          if (answered) return;
          const correct = i === ex.answer;
          b.classList.add(correct ? 'correct' : 'wrong');
          if (!correct) opts.children[ex.answer].classList.add('correct');
          [...opts.children].forEach(c => c.disabled = true);
          finish(correct);
        };
        opts.appendChild(b);
      });
      block.appendChild(opts);
      break;
    }

    case 'listen': {
      const playBtn = document.createElement('button');
      playBtn.className = 'btn ghost';
      playBtn.textContent = '🔊 Прослушать';
      let plays = 0;
      playBtn.onclick = () => { speak(ex.audio_text); plays++; if (plays >= 3) playBtn.disabled = false; };
      block.appendChild(playBtn);
      const opts = document.createElement('div');
      opts.className = 'opts';
      opts.style.marginTop = '12px';
      ex.options.forEach((opt, i) => {
        const b = document.createElement('button');
        b.className = 'opt';
        b.textContent = opt;
        b.onclick = () => {
          if (answered) return;
          const correct = i === ex.answer;
          b.classList.add(correct ? 'correct' : 'wrong');
          if (!correct) opts.children[ex.answer].classList.add('correct');
          [...opts.children].forEach(c => c.disabled = true);
          finish(correct);
        };
        opts.appendChild(b);
      });
      block.appendChild(opts);
      break;
    }

    case 'gap': {
      const parts = ex.prompt.split('___');
      const s = document.createElement('div');
      s.className = 'gap-sentence';
      s.innerHTML = `${esc(parts[0])}<span class="blank">&nbsp;</span>${esc(parts[1] || '')}`;
      const input = document.createElement('input');
      input.className = 'gap-input';
      input.placeholder = ex.placeholder || 'впиши слово';
      input.autocapitalize = 'off';
      input.autocomplete = 'off';
      const check = document.createElement('button');
      check.className = 'btn';
      check.textContent = 'Проверить';
      check.onclick = () => {
        if (answered) return;
        const val = input.value.trim().toLowerCase();
        const answers = Array.isArray(ex.answer) ? ex.answer : [ex.answer];
        const correct = answers.includes(val);
        s.querySelector('.blank').textContent = ' ' + (answers[0]) + ' ';
        input.disabled = true;
        check.disabled = true;
        input.classList.add(correct ? 'correct' : 'wrong');
        finish(correct);
      };
      input.addEventListener('keydown', e => { if (e.key === 'Enter') check.click(); });
      block.appendChild(s);
      block.appendChild(input);
      actions.appendChild(check);
      break;
    }

    case 'type': {
      const input = document.createElement('input');
      input.className = 'gap-input';
      input.placeholder = 'переведи и нажми Enter';
      input.autocapitalize = 'off';
      const check = document.createElement('button');
      check.className = 'btn';
      check.textContent = 'Проверить';
      check.onclick = () => {
        if (answered) return;
        const norm = v => v.trim().toLowerCase().replace(/[.!?,]/g, '');
        const answers = Array.isArray(ex.answer) ? ex.answer : [ex.answer];
        const correct = answers.map(norm).includes(norm(input.value));
        if (!correct) promptEl.insertAdjacentHTML('beforeend', `<div class="small muted">Правильный ответ: <b>${esc(answers[0])}</b></div>`);
        input.disabled = true;
        check.disabled = true;
        finish(correct);
      };
      input.addEventListener('keydown', e => { if (e.key === 'Enter') check.click(); });
      block.appendChild(input);
      actions.appendChild(check);
      break;
    }

    case 'order': {
      const line = document.createElement('div');
      line.className = 'order-line';
      const bank = document.createElement('div');
      bank.className = 'word-bank';
      let chips = [...ex.words];
      // перемешиваем, гарантируя не-исходный порядок
      for (let i = chips.length - 1; i > 0; i--) {
        const j = Math.floor(Math.random() * (i + 1));
        [chips[i], chips[j]] = [chips[j], chips[i]];
      }
      const selected = [];
      chips.forEach((w, idx) => {
        const chip = document.createElement('button');
        chip.className = 'word-chip';
        chip.textContent = w;
        chip.onclick = () => {
          if (answered) return;
          selected.push(idx);
          line.appendChild(chip.cloneNode(true));
          chip.classList.add('used');
        };
        bank.appendChild(chip);
      });
      const check = document.createElement('button');
      check.className = 'btn';
      check.textContent = 'Проверить';
      check.onclick = () => {
        if (answered) return;
        const built = [...line.children].map(c => c.textContent).join(' ');
        const correct = built.toLowerCase() === ex.answer.toLowerCase();
        line.insertAdjacentHTML('beforeend', correct ? '' : `<span class="small muted" style="align-self:center">Правильно: <b>${esc(ex.answer)}</b></span>`);
        bank.style.pointerEvents = 'none';
        check.disabled = true;
        finish(correct);
      };
      block.appendChild(line);
      block.appendChild(bank);
      actions.appendChild(check);
      break;
    }

    case 'match': {
      const grid = document.createElement('div');
      grid.className = 'match-grid';
      const leftCol = document.createElement('div');
      leftCol.className = 'match-col';
      const rightCol = document.createElement('div');
      rightCol.className = 'match-col';
      const left = [...ex.pairs].sort(() => Math.random() - .5);
      const right = [...ex.pairs].sort(() => Math.random() - .5);
      let selL = null, selR = null, matched = 0;
      function tryMatch() {
        if (!selL || !selR) return;
        const correct = selL.dataset.k === selR.dataset.k;
        selL.classList.add(correct ? 'correct' : 'wrong');
        selR.classList.add(correct ? 'correct' : 'wrong');
        if (correct) {
          matched++;
          selL.onclick = selR.onclick = null;
          if (matched === ex.pairs.length) finish(true);
        } else {
          setTimeout(() => {
            selL?.classList.remove('wrong', 'sel');
            selR?.classList.remove('wrong', 'sel');
          }, 700);
          selL = selR = null;
          return;
        }
        selL = selR = null;
      }
      left.forEach(p => {
        const b = document.createElement('button');
        b.className = 'match-item';
        b.dataset.k = p.en;
        b.textContent = p.en;
        b.onclick = () => { if (answered) return; leftCol.querySelectorAll('.sel').forEach(x => x.classList.remove('sel')); b.classList.add('sel'); selL = b; tryMatch(); };
        leftCol.appendChild(b);
      });
      right.forEach(p => {
        const b = document.createElement('button');
        b.className = 'match-item';
        b.dataset.k = p.en;
        b.textContent = showRu === false ? '•••' : p.ru;
        b.onclick = () => { if (answered) return; rightCol.querySelectorAll('.sel').forEach(x => x.classList.remove('sel')); b.classList.add('sel'); selR = b; tryMatch(); };
        rightCol.appendChild(b);
      });
      grid.appendChild(leftCol);
      grid.appendChild(rightCol);
      block.appendChild(grid);
      break;
    }

    default:
      block.innerHTML = `<div class="tip-box">Неизвестный тип упражнения: ${esc(ex.type)}</div>`;
  }

  block.appendChild(actions);
  block.appendChild(feedback);
  container.appendChild(block);

  return {
    answered: () => answered,
  };
}
