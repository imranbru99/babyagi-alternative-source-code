(() => {
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  $$('[data-toggle]').forEach(b => b.onclick = () => document.getElementById(b.dataset.toggle).classList.toggle('open'));
  $$('[data-submit]').forEach(s => s.onchange = () => s.form.submit());
  $$('[data-print]').forEach(b => b.onclick = () => print());
  const sent = new WeakMap();
  document.addEventListener('submit', e => {
    const b = e.submitter, f = e.target; if (b && b.dataset.confirm && !confirm(b.dataset.confirm)) return e.preventDefault();
    if (e.defaultPrevented || f.getAttribute('method') !== 'post') return;
    const what = [b?.getAttribute('formaction') || f.getAttribute('action'), ...[...new FormData(f)].map(([k, v]) => k + '=' + (v.name ?? v)), b?.name, b?.value].join('\n');
    if (sent.get(f) === what) return e.preventDefault(); // a double click sends the same form only once
    setTimeout(() => { if (!e.defaultPrevented) { sent.set(f, what); setTimeout(() => sent.delete(f), 10000); } });
  });
  const links = $$('aside nav a').filter(a => location.pathname === a.pathname || (!['/app', '/admin'].includes(a.pathname) && location.pathname.startsWith(a.pathname + '/')));
  if (links.length) links.at(-1).classList.add('on');
  if (document.body.classList.contains('app')) {
    const es = new EventSource('/app/live'); window.live = es;
    addEventListener('pagehide', () => es.close()); addEventListener('pageshow', e => { if (e.persisted) location.reload(); });
    es.addEventListener('notification', e => {
      const d = JSON.parse(e.data), u = $('#unread'); u.hidden = false; u.textContent = +(u.textContent || 0) + 1;
      const t = document.createElement('a'); t.className = 'toast'; t.textContent = d.title; t.href = d.href || '/app/notifications'; document.body.append(t); setTimeout(() => t.remove(), 6000);
    });
  }
})();
(() => {
  // another person or the model changed the open goal: show the new state, but never while somebody is writing
  const box = document.querySelector('[data-goal]'); if (!box || !window.live) return;
  const id = +box.dataset.goal, busy = () => box.dataset.keep !== undefined || document.querySelector('details.pop[open]') || /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName || '');
  let wait = 0;
  window.live.addEventListener('goal', e => {
    if (JSON.parse(e.data).id !== id) return;
    clearTimeout(wait);
    wait = setTimeout(async () => {
      if (!busy()) {
        try {
          const r = await fetch(location.href); if (!r.ok) throw 0;
          const d = new DOMParser().parseFromString(await r.text(), 'text/html').querySelector('[data-goal]');
          if (d && !busy()) { box.innerHTML = d.innerHTML; return; }
        } catch {}
      }
      if (document.querySelector('.fresh')) return;
      const b = document.createElement('button'); b.className = 'btn fresh'; b.textContent = 'This goal has changed. Show the new state'; b.onclick = () => location.reload(); document.body.append(b);
    }, 500);
  });
})();
(() => {
  const at = document.getElementById('tree'); if (!at) return;
  const NS = 'http://www.w3.org/2000/svg', el = (n, a, t) => { const e = document.createElementNS(NS, n); for (const k in a) e.setAttribute(k, a[k]); if (t !== undefined) e.textContent = t; return e; };
  const cut = (s, n) => { const g = [...new Intl.Segmenter().segment(s)].map(x => x.segment); return g.length > n ? g.slice(0, n - 1).join('') + '\u2026' : s; };
  const open = s => s === 'open' || s === 'working' || s === 'checking';
  fetch(at.dataset.src).then(r => r.json()).then(d => {
    const by = new Map(d.tasks.map(t => [t.id, { ...t, kids: [] }])), root = { id: 0, title: d.goal, kids: [] };
    for (const t of by.values()) (by.get(t.cause_task) || root).kids.push(t);
    const W = 230, GAP = 46, H = 42; let row = 0, deep = 0;
    const put = (t, x) => { deep = Math.max(deep, x); t.x = x; if (!t.kids.length) t.y = row++; else { t.kids.forEach(k => put(k, x + 1)); t.y = (t.kids[0].y + t.kids.at(-1).y) / 2; } };
    put(root, 0);
    const svg = el('svg', { width: (deep + 1) * (W + GAP) + 4, height: row * (H + 12) + 16, role: 'img', 'aria-label': 'Family tree of the tasks' }), px = t => t.x * (W + GAP) + 2, py = t => t.y * (H + 12) + 8;
    const walk = t => {
      for (const k of t.kids) { const x1 = px(t) + W, y1 = py(t) + H / 2, x2 = px(k), y2 = py(k) + H / 2, m = (x1 + x2) / 2; k.line = el('path', { d: `M${x1} ${y1}C${m} ${y1} ${m} ${y2} ${x2} ${y2}` }); svg.append(k.line); walk(k); }
      const g = el('a', t.id ? { href: '/app/tasks/' + t.id } : {}); g.append(el('title', {}, t.title), el('rect', { x: px(t), y: py(t), width: W, height: H, rx: 4 }));
      g.append(el('text', { x: px(t) + 10, y: py(t) + 18 }, cut((t.n ? '#' + t.n + ' ' : '') + t.title, 30)), t.sub = el('text', { x: px(t) + 10, y: py(t) + 34, class: 'sub' }, '')); t.g = g; svg.append(g);
    }; walk(root); at.replaceChildren(svg); root.g.setAttribute('class', 'n-goal');
    // the size of the list after every event is the scale of the slider
    const ev = d.events, n = ev.length, size = [], state = new Map(); let k = 0;
    ev.forEach(e => { if (open(state.get(e.t))) k--; state.set(e.t, e.s); if (open(e.s)) k++; size.push(k); });
    const slide = document.getElementById('when'), say = document.getElementById('say'), area = document.getElementById('area'), play = document.getElementById('play');
    slide.max = n; const top = Math.max(1, ...size), X = i => i / Math.max(1, n) * 1000, Y = v => 82 - v / top * 74;
    let path = 'M0 84'; size.forEach((v, i) => { path += `L${X(i)} ${Y(i ? size[i - 1] : 0)}L${X(i + 1)} ${Y(v)}`; }); area.append(el('path', { d: path + 'L1000 84Z' }));
    const cur = el('line', { y1: 0, y2: 84 }); area.append(cur);
    const show = i => {
      const st = new Map(); for (let j = 0; j < i; j++) st.set(ev[j].t, ev[j].s);
      for (const t of by.values()) { const s = st.get(t.id), on = !!s; t.g.style.display = t.line.style.display = on ? '' : 'none'; if (on) { t.g.setAttribute('class', 'n-' + s + (i < n && i && ev[i - 1].t === t.id ? ' new' : '')); t.sub.textContent = s; } }
      const e = ev[i - 1], when = e && new Date(e.at * 1000).toLocaleString('en-GB', { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' }), t = e && by.get(e.t);
      say.textContent = e ? `${when}: ${t ? '#' + t.n + ' ' : ''}${e.w}${d.names[e.u] ? ', ' + d.names[e.u] : ''}. ${size[i - 1]} open.` : 'The beginning: no tasks yet.';
      cur.setAttribute('x1', X(i)); cur.setAttribute('x2', X(i));
    };
    slide.value = n; show(n); let timer = 0; const halt = () => { clearInterval(timer); timer = 0; play.textContent = +slide.value > 0 && +slide.value < n ? 'Play on' : 'Play from the start'; };
    slide.oninput = () => { halt(); show(+slide.value); };
    play.onclick = () => { if (timer) return halt(); if (+slide.value >= n) slide.value = 0; play.textContent = 'Stop'; timer = setInterval(() => { slide.value = +slide.value + 1; show(+slide.value); if (+slide.value >= n) halt(); }, Math.max(60, Math.min(700, 24000 / Math.max(1, n)))); };
  }).catch(() => { at.textContent = 'The tree could not be loaded. Load the page again.'; });
})();
