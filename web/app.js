'use strict';
const SPAN = 60000;
let hist = [], live = false, lastMsg = 0, source, cores = false, shown = '';
const $ = id => document.getElementById(id);
const css = getComputedStyle(document.documentElement);
const color = Object.fromEntries(['cpu', 'mem', 'disk', 'net', 'gpu'].map(k => [k, css.getPropertyValue('--' + k).trim()]));

/* ---- numbers ---- */
const num = (v, d = 0) => v.toLocaleString('ru-RU', {minimumFractionDigits: d, maximumFractionDigits: d});
const pct = v => num(v) + ' %';
const GB = 2 ** 30;
const gb = (v, d = 1) => num(v / GB, d) + ' ГБ';
function bytes(v) {
  const u = ['Б', 'КБ', 'МБ', 'ГБ', 'ТБ'];
  let i = 0;
  while (v >= 1000 && i < 4) { v /= 1024; i++; }
  return num(v, v < 10 && i > 1 ? 1 : 0) + ' ' + u[i];
}
const rate = v => bytes(v) + '/с';
function bits(v) { // network speeds are counted in thousands
  const u = ['бит/с', 'Кбит/с', 'Мбит/с', 'Гбит/с'];
  let i = 0;
  while (v >= 1000 && i < 3) { v /= 1000; i++; }
  return num(v, v < 10 && i > 1 ? 1 : 0) + ' ' + u[i];
}
function clock(s) {
  const p = n => String(n).padStart(2, '0');
  return Math.floor(s / 86400) + ':' + p(Math.floor(s / 3600) % 24) + ':' + p(Math.floor(s / 60) % 60) + ':' + p(s % 60);
}
const nice = max => { // a round upper bound for speed graphs
  const p = 10 ** Math.floor(Math.log10(max));
  return [1, 2, 5, 10].map(m => m * p).find(v => v >= max);
};

/* ---- devices ---- */
const find = (list, id) => list.find(x => String(x.id) === id);
const engName = n => ({Copy: 'Копирование', VideoEncode: 'Кодирование видео', VideoDecode: 'Декодирование видео', VideoProcessing: 'Обработка видео'})[n] || n;
const netTitle = n => ({wifi: 'Wi‑Fi', mobile: 'Мобильная сеть'})[n.kind] || 'Ethernet';
const netMax = id => {
  let m = 12500;
  for (const s of hist) { const n = find(s.nets, id); if (n) m = Math.max(m, n.send, n.recv); }
  return nice(m * 8) / 8;
};

function devices(s) {
  const out = [
    {id: 'cpu', kind: 'cpu', title: 'ЦП', sub: s.cpu.name, val: `${pct(s.cpu.util)}  ${num(s.cpu.mhz / 1000, 2)} ГГц`, get: x => x.cpu.util, max: 100},
    {id: 'mem', kind: 'mem', title: 'Память', sub: '', val: `${num(s.mem.used / GB, 1)}/${gb(s.mem.total)} (${pct(s.mem.used / s.mem.total * 100)})`, get: x => x.mem.used, max: s.mem.total},
  ];
  for (const d of s.disks) out.push({id: 'disk-' + d.id, kind: 'disk', title: `Диск ${d.id}${d.letters ? ` (${d.letters})` : ''}`, sub: d.model || d.kind, val: pct(d.active), get: x => find(x.disks, String(d.id))?.active, max: 100});
  for (const n of s.nets) out.push({id: 'net-' + n.id, kind: 'net', title: netTitle(n), sub: n.desc || n.name, val: `О: ${bits(n.send * 8)}  П: ${bits(n.recv * 8)}`, get: x => find(x.nets, n.id)?.recv, get2: x => find(x.nets, n.id)?.send, max: netMax(n.id)});
  s.gpus.forEach((g, i) => out.push({id: 'gpu-' + g.id, kind: 'gpu', title: 'ГП ' + i, sub: g.name, val: pct(g.util) + (g.temp ? `  (${num(g.temp)} °C)` : ''), get: x => find(x.gpus, g.id)?.util, max: 100}));
  return out;
}

/* ---- graphs ---- */
function draw(cv, o) {
  const w = cv.clientWidth, h = cv.clientHeight, dpr = window.devicePixelRatio || 1;
  if (!w || !h) return;
  if (cv.width !== Math.round(w * dpr) || cv.height !== Math.round(h * dpr)) { cv.width = Math.round(w * dpr); cv.height = Math.round(h * dpr); }
  const c = cv.getContext('2d');
  c.setTransform(dpr, 0, 0, dpr, 0, 0);
  c.clearRect(0, 0, w, h);
  c.lineWidth = 1;
  if (o.grid) {
    c.strokeStyle = '#303030';
    c.beginPath();
    for (let i = 1; i < 6; i++) { const x = Math.round(w * i / 6) + .5; c.moveTo(x, 0); c.lineTo(x, h); }
    for (let i = 1; i < 4; i++) { const y = Math.round(h * i / 4) + .5; c.moveTo(0, y); c.lineTo(w, y); }
    c.stroke();
  }
  const end = hist.length ? hist[hist.length - 1].t : 0;
  const X = t => w - (end - t) / SPAN * w, Y = v => h - 1 - Math.min(v / o.max, 1) * (h - 2);
  c.lineJoin = 'round';
  const line = (get, dash, fill) => {
    const runs = [];
    let run = null, prev = 0;
    for (const s of hist) {
      const v = get(s);
      if (v == null) { run = null; continue; }
      if (!run || s.t - prev > 3500) runs.push(run = []); // a pause stays a gap
      run.push([X(s.t), Y(v)]);
      prev = s.t;
    }
    for (const r of runs) {
      c.beginPath();
      r.forEach(([x, y], i) => i ? c.lineTo(x, y) : c.moveTo(x, y));
      if (fill) {
        c.save();
        c.lineTo(r[r.length - 1][0], h); c.lineTo(r[0][0], h); c.closePath();
        c.globalAlpha = .18; c.fillStyle = o.color; c.fill();
        c.restore();
        c.beginPath();
        r.forEach(([x, y], i) => i ? c.lineTo(x, y) : c.moveTo(x, y));
      }
      c.setLineDash(dash); c.strokeStyle = o.color; c.lineWidth = o.grid ? 2 : 1.5; c.stroke(); c.setLineDash([]);
    }
  };
  line(o.get, [], true);
  if (o.get2) line(o.get2, [5, 3], false);
  c.strokeStyle = o.color; c.globalAlpha = .75; c.lineWidth = 1; c.strokeRect(.5, .5, w - 1, h - 1); c.globalAlpha = 1;

  if (cv.touchX == null || !o.fmt || !hist.length) return;
  const s = hist.reduce((a, b) => Math.abs(X(b.t) - cv.touchX) < Math.abs(X(a.t) - cv.touchX) ? b : a);
  if (o.get(s) == null) return;
  const x = Math.min(Math.max(X(s.t), 1), w - 1), text = `${o.fmt(s)}, ${Math.round((end - s.t) / 1000)} с назад`;
  c.strokeStyle = '#f3f3f3'; c.beginPath(); c.moveTo(x, 0); c.lineTo(x, h); c.stroke();
  c.fillStyle = o.color; c.strokeStyle = '#1f1f1f'; c.lineWidth = 2;
  c.beginPath(); c.arc(x, Y(o.get(s)), 5, 0, 7); c.fill(); c.stroke();
  c.font = '600 14px -apple-system,"Segoe UI",sans-serif';
  const tw = c.measureText(text).width + 16, tx = Math.min(Math.max(x - tw / 2, 3), w - tw - 3);
  c.fillStyle = '#3a3a3a'; c.fillRect(tx, 5, tw, 26);
  c.fillStyle = '#f3f3f3'; c.fillText(text, tx + 8, 23);
}
function scrub(cv, redraw) {
  const at = e => { cv.touchX = e.clientX - cv.getBoundingClientRect().left; redraw(); };
  const off = () => { cv.touchX = null; redraw(); };
  cv.addEventListener('pointerdown', at);
  cv.addEventListener('pointermove', at);
  for (const n of ['pointerleave', 'pointercancel']) cv.addEventListener(n, off);
  cv.addEventListener('pointerup', e => { if (e.pointerType !== 'mouse') off(); });
}

/* ---- page building ---- */
function el(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
}
const set = (e, t) => { if (e.textContent !== t) e.textContent = t; };
const cards = new Map();
function drawList(devs) {
  const box = $('cards');
  for (const [id, c] of cards) if (!devs.some(d => d.id === id)) { c.root.remove(); cards.delete(id); }
  devs.forEach((d, i) => {
    let c = cards.get(d.id);
    if (!c) {
      c = {root: el('button', 'card'), g: el('div', 'g'), cv: el('canvas'), t: el('b'), s: el('span'), v: el('span', 'v')};
      const txt = el('div');
      c.cv.setAttribute('aria-hidden', 'true');
      c.g.append(c.cv); txt.append(c.t, c.s, c.v); c.root.append(c.g, txt);
      c.root.onclick = () => { location.hash = d.id; };
      cards.set(d.id, c);
    }
    if (box.children[i] !== c.root) box.insertBefore(c.root, box.children[i] || null);
    set(c.t, d.title); set(c.s, d.sub); set(c.v, d.val);
    c.root.setAttribute('aria-current', String(d.id === shown));
    draw(c.cv, {get: d.get, get2: d.get2, max: d.max, color: color[d.kind]});
  });
}

let view = null; // {id, update}
function build(d, s) {
  const root = $('detail');
  root.replaceChildren();
  const plots = [], texts = [];
  const kind = d.kind, id = d.id.slice(d.id.indexOf('-') + 1);
  const cur = x => kind === 'cpu' ? x.cpu : kind === 'mem' ? x.mem : find(x[kind + 's'], id);
  const bind = (e, f) => { texts.push([e, f]); return e; };
  const back = el('button', 'back', 'Все показатели');
  back.onclick = () => { location.hash = ''; };
  const top = el('div', 'top');
  top.append(bind(el('h2'), () => d.title), bind(el('p'), x => ({cpu: () => x.cpu.name, mem: () => [gb(x.mem.installed || x.mem.total), x.mem.kind].filter(Boolean).join(' '), disk: () => cur(x).model, net: () => cur(x).desc, gpu: () => cur(x).name})[kind]()));
  root.append(back, top);
  const cap = (parent, l, r, foot) => {
    const c = el('div', 'cap' + (foot ? ' foot' : ''));
    for (const v of [l, r]) c.append(typeof v === 'function' ? bind(el('span'), v) : el('span', '', v));
    parent.append(c);
  };
  const plot = (parent, cls, opt) => {
    const b = el('div', 'plot ' + cls), cv = el('canvas'), p = {cv, opt};
    cv.setAttribute('role', 'img');
    cv.setAttribute('aria-label', opt.label);
    b.append(cv); parent.append(b); plots.push(p);
    if (opt.fmt) scrub(cv, () => drawPlot(p));
    return p;
  };
  const stats = (cls, rows) => {
    const dl = el('dl', cls);
    for (const [k, f] of rows) { const w = cls ? dl : dl.appendChild(el('div')); w.append(el('dt', '', k), bind(el('dd'), f)); }
    root.append(dl);
  };
  const has = (v, f) => v ? f(v) : '—';

  if (kind === 'cpu') {
    root.append(bind(el('div', 'big'), x => pct(x.cpu.util)));
    const seg = el('div', 'seg');
    for (const [name, v] of [['Общая', false], ['По ядрам', true]]) {
      const b = el('button', '', name);
      b.setAttribute('aria-pressed', String(cores === v));
      b.onclick = () => { cores = v; view = null; render(); };
      seg.append(b);
    }
    root.append(seg);
    cap(root, cores ? 'Логические процессоры, %' : 'Использование, %', '100 %');
    if (cores) {
      const n = s.cpu.per.length, g = el('div', 'cores' + (n > 32 ? ' many' : ''));
      root.append(g);
      for (let i = 0; i < n; i++) plot(g, '', {get: x => x.cpu.per[i], max: 100, label: 'Логический процессор ' + i});
    } else plot(root, '', {grid: true, get: x => x.cpu.util, max: 100, fmt: x => pct(x.cpu.util), label: 'Загрузка процессора за минуту'});
    cap(root, '60 секунд', '0', true);
    stats('', [['Скорость', x => num(x.cpu.mhz / 1000, 2) + ' ГГц'], ['Время работы', x => clock(x.uptime)], ['Процессы', x => num(x.cpu.procs)], ['Потоки', x => num(x.cpu.threads)], ['Дескрипторы', x => num(x.cpu.handles)]]);
    stats('st', [['Базовая скорость', x => num(x.cpu.baseMhz / 1000, 2) + ' ГГц'], ['Сокетов', x => num(x.cpu.sockets)], ['Ядра', x => num(x.cpu.cores)], ['Логических процессоров', x => num(x.cpu.logical)],
      ['Виртуализация', x => ({on: 'Включено', off: 'Отключено'})[x.cpu.virt] || '—'], ['Кэш L1', x => has(x.cpu.l1, bytes)], ['Кэш L2', x => has(x.cpu.l2, bytes)], ['Кэш L3', x => has(x.cpu.l3, bytes)]]);
  } else if (kind === 'mem') {
    root.append(bind(el('div', 'big'), x => pct(x.mem.used / x.mem.total * 100)));
    cap(root, 'Использование памяти', x => gb(x.mem.total));
    plot(root, '', {grid: true, get: x => x.mem.used, max: s.mem.total, fmt: x => gb(x.mem.used), label: 'Занятая память за минуту'});
    cap(root, '60 секунд', '0', true);
    cap(root, 'Структура памяти', '');
    const bar = el('div', 'bar'), key = el('div', 'key'), parts = [
      ['u', 'Используется', m => m.used - Math.min(m.modified, m.used)], ['m', 'Изменена', m => Math.min(m.modified, m.used)], ['s', 'Кэш', m => Math.min(m.standby, m.avail)], ['f', 'Свободно', m => m.avail - Math.min(m.standby, m.avail)]];
    const segs = parts.map(([c, name, f]) => {
      const i = el('i', c), k = el('span');
      k.append(el('i', c), bind(el('span'), x => `${name} ${gb(f(x.mem))}`));
      bar.append(i); key.append(k);
      return x => { i.style.flex = `${f(x.mem) / x.mem.total} 0 0`; };
    });
    root.append(bar, key);
    texts.push([null, x => segs.forEach(f => f(x))]);
    stats('', [['Используется', x => gb(x.mem.used)], ['Доступно', x => gb(x.mem.avail)], ['Выделено', x => `${num(x.mem.committed / GB, 1)}/${gb(x.mem.commitLimit)}`], ['Кэшировано', x => gb(x.mem.standby + x.mem.modified)], ['Выгружаемый пул', x => bytes(x.mem.paged)], ['Невыгружаемый пул', x => bytes(x.mem.nonPaged)]]);
    stats('st', [['Скорость', x => has(x.mem.mts, v => num(v) + ' МТ/с')], ['Использовано гнёзд', x => x.mem.slots ? `${x.mem.slotsUsed} из ${x.mem.slots}` : '—'], ['Форм-фактор', x => x.mem.form || '—'], ['Зарезервировано аппаратно', x => x.mem.installed > x.mem.total ? bytes(x.mem.installed - x.mem.total) : '—']]);
  } else if (kind === 'disk') {
    root.append(bind(el('div', 'big'), x => pct(cur(x).active)));
    cap(root, 'Активное время', '100 %');
    plot(root, '', {grid: true, get: x => cur(x)?.active, max: 100, fmt: x => pct(cur(x).active), label: 'Активное время диска за минуту'});
    const top2 = () => nice(Math.max(102400, ...hist.map(x => { const c = cur(x); return c ? Math.max(c.read, c.write) : 0; })));
    cap(root, 'Скорость обмена', () => rate(top2()));
    plot(root, 's', {grid: true, get: x => cur(x)?.read, get2: x => cur(x)?.write, max: top2, fmt: x => `Чт. ${rate(cur(x).read)}, зап. ${rate(cur(x).write)}`, label: 'Скорость чтения и записи за минуту'});
    cap(root, '60 секунд', '0', true);
    legend(root, 'Чтение', 'Запись', color.disk);
    stats('', [['Скорость чтения', x => rate(cur(x).read)], ['Скорость записи', x => rate(cur(x).write)], ['Среднее время ответа', x => num(cur(x).respMs, 1) + ' мс'], ['Активное время', x => pct(cur(x).active)]]);
    stats('st', [['Ёмкость', x => has(cur(x).size, v => gb(v, 0))], ['Тип', x => cur(x).kind || '—'], ['Тома', x => cur(x).letters || '—']]);
  } else if (kind === 'net') {
    root.append(bind(el('div', 'big'), x => bits(cur(x).recv * 8)));
    cap(root, 'Пропускная способность', () => bits(netMax(id) * 8));
    plot(root, '', {grid: true, get: x => cur(x)?.recv, get2: x => cur(x)?.send, max: () => netMax(id), fmt: x => `П ${bits(cur(x).recv * 8)}, О ${bits(cur(x).send * 8)}`, label: 'Приём и отправка за минуту'});
    cap(root, '60 секунд', '0', true);
    legend(root, 'Получение', 'Отправка', color.net);
    stats('', [['Получение', x => bits(cur(x).recv * 8)], ['Отправка', x => bits(cur(x).send * 8)]]);
    stats('st', [['Подключение', x => cur(x).name], ['Скорость линии', x => has(cur(x).link, bits)], ['IPv4-адрес', x => cur(x).ipv4 || '—'], ['IPv6-адрес', x => cur(x).ipv6 || '—']]);
  } else {
    root.append(bind(el('div', 'big'), x => pct(cur(x).util)));
    const g = el('div', 'pair');
    root.append(g);
    const names = cur(s).engines.map(e => e.name).slice(0, 4);
    for (const n of names) {
      const load = x => cur(x)?.engines.find(e => e.name === n)?.util;
      const b = el('div');
      g.append(b);
      cap(b, engName(n), x => pct(load(x) || 0));
      plot(b, '', {get: load, max: 100, label: engName(n)});
    }
    const mem = (title, used, total) => {
      cap(root, title, x => gb(cur(x)[total]));
      plot(root, 's', {grid: true, get: x => cur(x)?.[used], max: () => cur(hist[hist.length - 1])?.[total] || GB, fmt: x => gb(cur(x)[used]), label: title});
    };
    if (cur(s).dedTotal) mem('Выделенная память ГП', 'dedUsed', 'dedTotal');
    if (cur(s).shTotal) mem('Общая память ГП', 'shUsed', 'shTotal');
    cap(root, '60 секунд', '0', true);
    const of = (u, t) => x => `${num(cur(x)[u] / GB, 1)}/${gb(cur(x)[t])}`;
    stats('', [['Использование', x => pct(cur(x).util)], ['Температура', x => has(cur(x).temp, v => num(v) + ' °C')], ['Выделенная память', of('dedUsed', 'dedTotal')], ['Общая память', of('shUsed', 'shTotal')]]);
  }
  const drawPlot = p => { const m = p.opt.max; draw(p.cv, {...p.opt, color: color[kind], max: typeof m === 'function' ? m() : m}); };
  view = {id: d.id, shape: shape(d, s), update(x, nd) {
    d = nd;
    for (const [e, f] of texts) e ? set(e, f(x)) : f(x);
    plots.forEach(drawPlot);
  }};
}
function legend(root, solid, dashed, col) {
  const k = el('div', 'key');
  for (const [n, c] of [[solid, 'ln'], [dashed, 'ln ds']]) { const s = el('span'), i = el('i', c); i.style.borderColor = col; s.append(i, n); k.append(s); }
  root.append(k);
}
// The page is rebuilt only when its set of graphs changes.
const shape = (d, s) => d.kind === 'cpu' ? s.cpu.per.length : d.kind === 'gpu' ? find(s.gpus, d.id.slice(4)).engines.map(e => e.name).slice(0, 4).join() : d.kind === 'mem' ? s.mem.total : '';

const wide = matchMedia('(min-width:700px)');
function render() {
  document.body.classList.toggle('lost', !live);
  const s = hist[hist.length - 1];
  if (!s) return;
  set($('host'), s.host);
  set($('status'), live ? s.os : 'Нет связи с компьютером, данные за ' + new Date(s.t).toLocaleTimeString('ru-RU'));
  const devs = devices(s), want = decodeURIComponent(location.hash.slice(1));
  const d = devs.find(x => x.id === want) || (wide.matches ? devs[0] : null);
  shown = d ? d.id : '';
  document.body.classList.toggle('open', !!d && !wide.matches);
  if (d) {
    if (!view || view.id !== d.id || view.shape !== shape(d, s)) build(d, s);
    view.update(s, d);
  } else { view = null; $('detail').replaceChildren(); }
  drawList(devs);
}
addEventListener('hashchange', () => { render(); scrollTo(0, 0); $('detail').scrollTop = 0; });
addEventListener('resize', render);

/* ---- connection ---- */
function connect() {
  if (source) source.close();
  lastMsg = Date.now();
  source = new EventSource('events');
  source.addEventListener('history', e => { hist = JSON.parse(e.data); live = true; lastMsg = Date.now(); render(); });
  source.addEventListener('tick', e => {
    const s = JSON.parse(e.data);
    hist = hist.filter(x => s.t - x.t <= SPAN + 1500 && x.t < s.t);
    hist.push(s);
    live = true; lastMsg = Date.now();
    render();
  });
  source.onerror = () => { live = false; if (!hist.length) set($('status'), 'Нет связи с компьютером. Он включён, а телефон в той же сети Wi‑Fi?'); render(); };
}
connect();
// iOS freezes the connection in the background without telling the page.
document.addEventListener('visibilitychange', () => { if (!document.hidden && Date.now() - lastMsg > 2500) connect(); });
setInterval(() => { if (!document.hidden && Date.now() - lastMsg > 6000) { live = false; render(); connect(); } }, 1000);
