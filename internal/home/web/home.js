// patchbreech - the page of one's own computer.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech
'use strict';

const SVG = 'http://www.w3.org/2000/svg';
const DAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
// The week as it is shown: from Monday. A day is kept as its number in DAYS.
const WEEK = [1, 2, 3, 4, 5, 6, 0], byWeek = (a, b) => WEEK.indexOf(a) - WEEK.indexOf(b);
const KINDS = {
  system: ['Operating system', 'system-wide'], driver: ['Driver or firmware', 'system-wide (kernel or firmware)'],
  network: ['Network-facing application', 'exposed to the network'], local: ['Local application', 'local files'],
  store: ['Packaged app', 'installed as a packaged app'], group: ['Group of runtimes or components', 'shared by other applications'],
  unknown: ['Unknown source', 'unknown'],
};
const GRADES = { 3: 'Critical vulnerability', 2: 'Security update', 1: 'Feature or bug-fix update' };
// The shape and the mark in it, for whoever cannot tell the colors apart.
const SIGNS = {
  3: ['M8 1 15.5 14.5H.5z', 'M8 6v4M8 12.2v.3'], 2: ['M8 .5 15.5 8 8 15.5.5 8z', 'M8 4.5v4.5M8 11.3v.3'],
  1: ['M8 1a7 7 0 1 0 0 14A7 7 0 0 0 8 1z', 'M8 11.5v-7M5 7.3l3-3 3 3'],
};
const COLORS = { 3: '#d63a22', 2: '#d9762e', 1: '#d9b24c' };
const SPANS = { 8: [4, 2], 4: [2, 2], 2: [2, 1], 1: [1, 1] };
const WAYS = [['automatic', 'Automatic'], ['manual', 'Manual'], ['excluded', 'Excluded']];

// The page is drawn at --scale, and browsers differ in whether 100vh is scaled
// with it: Edge and Chrome do so, WebKit (Safari, a Linux desktop) does not.
function fit() {
  const root = document.documentElement, scale = parseFloat(getComputedStyle(root).getPropertyValue('--scale'));
  if (!(scale > 0)) return; // the style sheet is not here yet
  const one = document.createElement('i'), all = document.createElement('i');
  one.style.cssText = 'position:fixed;visibility:hidden;width:100vw;height:100vh';
  all.style.cssText = 'position:fixed;visibility:hidden;inset:0';
  root.append(one, all);
  const drawn = one.offsetHeight / all.offsetHeight;
  if (drawn > 0 && isFinite(drawn)) for (const [name, unit] of [['--tall', 'vh'], ['--broad', 'vw']]) root.style.setProperty(name, (scale / drawn).toFixed(3) + unit);
  one.remove();
  all.remove();
}
fit();
addEventListener('load', fit);

let state = null, programs = [], history = { entries: [], all: 0 };
// picking: the time of a one-time installation is being chosen.
let picking = false;
let view = 'updates', off = new Set(), open = '', over = '', find = '', filter = 'All', shown = '', asking = '', first = 0, said = '', wentOut = false;
// A page that gave way to a new program opens on the tab it was on.
try {
  const was = sessionStorage.getItem('view');
  sessionStorage.removeItem('view');
  if (['updates', 'software', 'security', 'history', 'settings'].includes(was)) view = was;
} catch { /* no storage: the first tab */ }

// el makes an element. A property that begins with on listens, one that
// begins with -- is a variable of the style sheet.
function el(name, props, ...kids) {
  const [tag, ...classes] = name.split('.');
  const e = tag === 'svg' || tag === 'path' || tag === 'rect' || tag === 'circle' ? document.createElementNS(SVG, tag) : document.createElement(tag || 'div');
  if (classes.length) e.setAttribute('class', classes.join(' '));
  for (const [k, v] of Object.entries(props || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (k.startsWith('--')) e.style.setProperty(k, v);
    else if (k === 'checked' || k === 'disabled' || k === 'value') e[k] = v;
    else e.setAttribute(k, v === true ? '' : v);
  }
  e.append(...kids.flat(3).filter((x) => x !== null && x !== undefined && x !== false && x !== ''));
  return e;
}

function sign(grade, size) {
  const s = el('svg', { viewBox: '0 0 16 16', width: size, height: size, 'aria-hidden': 'true' });
  s.append(el('path', { d: SIGNS[grade][0], fill: COLORS[grade] }),
    el('path', { d: SIGNS[grade][1], fill: 'none', stroke: '#15171a', 'stroke-width': 1.8, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' }));
  return s;
}

const many = (n, one, more) => n + ' ' + (n === 1 ? one : more || one + 's');
const clock = (t) => { const [h, m] = t.split(':').map(Number); return (h % 12 || 12) + ':' + String(m).padStart(2, '0') + (h < 12 ? ' AM' : ' PM'); };
const day = (d) => d.toLocaleDateString('en-US', { weekday: 'long', month: 'long', day: 'numeric' });
const time = (d) => d.toLocaleTimeString('en-US', { hour: 'numeric', minute: '2-digit' });
// dayTime says a time to come: Saturday, Dec 26, 3:00 AM.
const dayTime = (at) => new Date(at).toLocaleString('en-US', { weekday: 'long', month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' });
// local is a time as a date-and-time field takes it, and tomorrow the
// one such a field begins with: three in the morning after this day.
const local = (d) => new Date(d - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
const tomorrow = () => { const d = new Date(); d.setDate(d.getDate() + 1); d.setHours(3, 0, 0, 0); return local(d); };

async function get(path) {
  const r = await fetch('/api/' + path);
  if (!r.ok) throw new Error('patchbreech answered ' + r.status + '.');
  return r.json();
}

// send asks for a change and shows what came of it.
// What the page of a publisher offers, asked for a program without a source.
let sourcing = '', sourceAt = '', sourceSaid = null;
async function lookAt(key) {
  sourceSaid = 'looking'; draw();
  try {
    const r = await fetch('/api/source', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ key, address: sourceAt }) });
    const got = await r.json();
    sourceSaid = r.ok ? got : { error: got.error };
  } catch {
    sourceSaid = { error: 'patchbreech does not answer. Its service may be stopped.' };
  }
  draw();
}

async function send(path, body) {
  try {
    const r = await fetch('/api/' + path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) });
    said = r.ok ? '' : (await r.json()).error;
    if (r.ok) seen = ''; // what was changed shows at once
  } catch {
    said = 'patchbreech does not answer. Its service may be stopped.';
  }
  await refresh();
  return !said;
}

let timer = 0, seen = '';
async function refresh() {
  clearTimeout(timer);
  try {
    const next = await get('state');
    // A program that was replaced serves a new page, and this one gives way to it.
    if (state && state.build && next.build && next.build !== state.build) {
      try { sessionStorage.setItem('view', view); } catch { /* the first tab, then */ }
      location.reload();
      return;
    }
    const mark = next.looked + '|' + next.looking + '|' + (next.work ? next.work.done : '') + '|' + next.removing + '|' + next.updates.map((u) => u.key + u.way + u.skipped).join();
    if (mark !== seen) {
      [programs, history] = await Promise.all([get('programs'), get('history')]);
      seen = mark;
    }
    // What was chosen for one installation does not stay chosen for the next:
    // after "Security updates only" nothing would be left ticked.
    if (state && state.work && !state.work.done && next.work && next.work.done) off = new Set();
    state = next;
    wentOut = false;
  } catch {
    wentOut = true;
  }
  draw();
  const busy = state && (state.looking || state.removing || (state.work && !state.work.done));
  timer = setTimeout(refresh, wentOut ? 5000 : busy ? 1000 : 20000);
}

// What there is to say about the updates now.
function facts() {
  const work = state.work, working = !!work && !work.done;
  // The outcome stays until the computer is scanned again.
  const told = !!work && work.done && !(new Date(state.looked) > new Date(work.ended));
  const wait = state.updates.filter((u) => u.way !== 'excluded' && !u.skipped && !u.blocked && u.to);
  const boots = state.updates.filter((u) => u.restart === 'pending'), held = state.updates.filter((u) => !wait.includes(u) && !boots.includes(u));
  const rows = working || told ? [...work.of, ...wait.filter((u) => !work.keys.includes(u.key))] : wait;
  const picked = wait.filter((u) => !off.has(u.key));
  const over = work ? work.keys.filter((k) => !['pending', 'installing'].includes(work.state[k])).length : 0;
  const good = work ? work.keys.filter((k) => work.state[k] === 'installed').length : 0;
  // closing: every update has ended and the check that follows still runs.
  return { work, working, told, wait, held, boots, rows, picked, over, good, closing: working && over === work.keys.length, now: work && work.of.find((u) => work.state[u.key] === 'installing'), together: work ? work.keys.filter((k) => work.state[k] === 'installing').length : 0 };
}

function ring(mode, share, step) {
  const whole = mode === 'whole', runs = mode === 'runs', turns = mode === 'turns';
  const box = el('div.ringed' + (whole ? '.whole' : '') + (runs ? '.runs' : '') + (turns ? '.turns' : ''));
  const art = [['fox.webp', !whole && !runs && !turns], ['sewing.webp', runs || turns], ['asleep.webp', whole]];
  for (const [src, on] of art) box.append(el('img.fox' + (on ? '.shown' : ''), { src, alt: '' }));
  const circle = () => { const s = el('svg.ring', { viewBox: '0 0 232 232' }); s.append(el('circle', { cx: 116, cy: 116, r: 106, transform: 'rotate(-90 116 116)' })); return s; };
  const done = circle(), back = circle(), needle = el('div.needle', { 'aria-hidden': 'true' }), thread = el('svg.ring', { viewBox: '0 0 232 232' });
  back.setAttribute('aria-hidden', 'true');
  done.classList.add('done');
  done.setAttribute('role', 'progressbar');
  done.setAttribute('aria-label', 'Progress');
  thread.append(el('path', { d: 'M113 10 C122 6.5 134 6.2 150 11.5 C134 11.8 123 13.5 113 13.5z', fill: '#f4f1ea', stroke: '#15171a' }), el('path', { d: 'M116.5 11 L121 10.2', stroke: '#15171a', 'stroke-width': 1.3, 'stroke-linecap': 'round' }));
  needle.append(thread);
  box.append(back, done, needle);
  box.move = (to, over) => {
    if (!turns) done.setAttribute('aria-valuenow', Math.round(to * 100));
    for (const e of [done, needle]) { e.style.setProperty('--step', over); if (!turns) e.style.setProperty('--done', to * 360 + 'deg'); }
  };
  box.move(share, step);
  return box;
}

// Each part of the page is made again only when what it shows has changed,
// so that nothing that moves starts over and the focus stays where it is.
const parts = {};
function part(id, box, what, make) {
  const mark = JSON.stringify(what);
  if (parts[id] && parts[id].box === box && parts[id].mark === mark) return;
  parts[id] = { box, mark };
  const on = box.contains(document.activeElement) ? document.activeElement : null, focus = on && on.dataset.k, from = on && on.selectionStart, top = box.scrollTop;
  box.replaceChildren(...[make()].flat(3).filter(Boolean));
  box.scrollTop = top;
  if (focus) {
    const back = box.querySelector('[data-k="' + CSS.escape(focus) + '"]');
    if (back) { back.focus({ preventScroll: true }); if (from !== null && from !== undefined && back.setSelectionRange) try { back.setSelectionRange(from, from); } catch { /* not a field for text */ } }
  }
}

// goingOn says how the uninstall or the new installation of a program stands:
// what happens now, since when, and the way out while there is one.
const overAMinute = () => !!state.removal && Date.now() - new Date(state.removal.since) > 60000;
function goingOn() {
  const r = state.removal, un = r.why === 'uninstall', desk = r.step === 'desk', check = r.step === 'check';
  const what = { uninstall: 'Uninstalling ', reinstall: 'Installing ', rollback: 'Rolling back ' }[r.why] + state.removing;
  const now = desk ? 'Its uninstaller asks questions. It is open on your screen: answer it there. It may be behind this window.'
    : check ? 'Checking the computer, which takes a minute or two.' : un ? 'Its uninstaller is running.' : 'Its installer is running.';
  return el('div.going' + (desk ? '.asks' : ''), null,
    el('div', { role: 'status' }, el('b', null, what), el('span', null, 'Step ' + (check ? 2 : 1) + ' of 2. ' + now)),
    el('time', { 'data-since': r.since, 'aria-label': 'Time so far' }),
    r.may_cancel && (desk || overAMinute()) && state.may && el('button.btn', { type: 'button', 'data-k': 'un-stop', title: desk ? undefined : 'Ends its uninstaller. The program can be left half uninstalled.', onclick: () => send('uninstall/cancel') }, 'Cancel'),
    el('i.sewing', { 'aria-hidden': 'true' }));
}
function count() {
  for (const e of document.querySelectorAll('[data-since]')) {
    const s = Math.max(0, Math.round((Date.now() - new Date(e.dataset.since)) / 1000));
    e.textContent = Math.floor(s / 60) + ':' + String(s % 60).padStart(2, '0');
  }
}
setInterval(count, 1000);

// The loose patches move only for somebody who looks: not behind another
// window, and not once nothing has been touched for half a minute.
let resting = 0;
function awake() {
  clearTimeout(resting);
  document.documentElement.classList.toggle('rests', !document.hasFocus());
  resting = setTimeout(() => document.documentElement.classList.add('rests'), 30000);
}
for (const e of ['focus', 'blur', 'pointermove', 'pointerdown', 'keydown', 'wheel']) addEventListener(e, awake, { passive: true });
awake();

// The browser's tab shows what is going on, with the icon and in words.
let tabbed = '', turn = 0;
function tab() {
  const f = state && facts(), n = f ? f.wait.length : 0, worst = f ? Math.max(0, ...f.wait.map((u) => u.grade)) : 0;
  const is = wentOut || !state ? 'off' : f.working || state.looking || state.removing ? 'work' : state.restart ? 'restart' : worst === 3 ? 'critical' : worst === 2 ? 'security' : n ? 'update' : 'calm';
  const still = is === 'work' && !matchMedia('(prefers-reduced-motion: reduce)').matches ? turn++ % 8 : 0;
  const src = 'icon-' + is + (is === 'work' ? still : '') + '.ico';
  const words = { off: 'Not answering', work: f && f.working ? 'Installing' : state && state.removal ? { uninstall: 'Uninstalling', reinstall: 'Installing', rollback: 'Rolling back' }[state.removal.why] : 'Checking', restart: 'Restart required', critical: many(n, 'update'), security: many(n, 'update'), update: many(n, 'update'), calm: 'Up to date' }[is];
  if (src !== tabbed) document.querySelector('link[rel=icon]').setAttribute('href', tabbed = src);
  document.title = words + ' - patchbreech';
}

let frame = null;
// The one place with the product's name: the bar at the top of the window.
// In the program's own window it is what moves the window, and has its
// buttons; a browser has its own.
const host = window.chrome && window.chrome.webview;
const BUTTONS = [['minimize', 'Minimize', 'M1 6h10'], ['maximize', 'Maximize', 'M1.5 1.5h9v9h-9z'], ['close', 'Close', 'M1 1l10 10M11 1L1 11']];
let large = false;
const titleBar = () => el('div.title' + (host ? '.moves' : ''), null, el('img.mark', { src: 'fox.webp', alt: '' }), el('img', { src: 'wordmark-dark.png', alt: 'patchbreech' }),
  host && el('div.window', null, BUTTONS.map(([word, name, path]) => {
    const back = word === 'maximize' && large;
    return el('button.' + word, { type: 'button', tabindex: '-1', 'aria-label': back ? 'Restore' : name, onclick: () => host.postMessage(word) },
      el('svg', { viewBox: '0 0 12 12', width: 12, height: 12, 'aria-hidden': 'true' }, el('path', { d: back ? 'M1.5 3.5h7v7h-7zM3.5 3.5v-2h7v7h-2' : path })));
  })));
if (host) {
  host.addEventListener('message', (e) => {
    if (e.data !== 'maximized' && e.data !== 'normal') return;
    large = e.data === 'maximized';
    const bar = document.querySelector('.title');
    if (bar) { const now = titleBar(); bar.replaceWith(now); if (frame) frame.title = now; }
  });
  host.postMessage('hello');
}

// The full window: asked of the program's own window, or opened by a browser.
const full = () => host ? host.postMessage('full') : window.open('/', '_blank', 'width=1280,height=860');
const little = matchMedia('(max-width:760px)');
little.addEventListener('change', () => draw());

let fox = null, foxMode = '';
function draw() {
  tab();
  if (!state) {
    if (wentOut) document.body.replaceChildren(el('p.note.bad', null, 'patchbreech does not answer. Its service may be stopped.'));
    return;
  }
  if (!state.set_up && state.may) { frame = null; firstRun(); return; }
  if (!frame) {
    for (const k of Object.keys(parts)) delete parts[k];
    fox = null;
    frame = { title: titleBar(), top: el('div.top'), notes: el('div'), view: el('div.view') };
    document.body.replaceChildren(el('div.app', null, frame.title, frame.top, frame.notes, frame.view));
  }
  const f = facts();
  const risk = state.updates.filter((u) => u.security).length;
  const checked = f.working ? (f.closing ? 'Checking what was installed' : 'Installing' + (f.now ? ' ' + one(f) : '')) : state.looking ? 'Checking for updates' : state.looked ? 'Last checked ' + time(new Date(state.looked)) : '';
  part('top', frame.top, [view, checked, risk, f.wait.length, state.may, f.working || state.looking || state.removing], () => [
    el('div.tabs', { role: 'tablist' }, [['updates', 'Updates', f.wait.length], ['software', 'Software'], ['security', 'Security', risk], ['history', 'History'], ['settings', 'Settings']].map(([id, name, n]) =>
      el('button.tab', { type: 'button', role: 'tab', 'data-k': id, 'aria-selected': String(view === id), onclick: () => show(id) }, name, n ? el('span.many', null, String(n)) : null))),
    el('span.quiet', null, checked),
    state.may && el('button.btn', { type: 'button', 'data-k': 'check', disabled: f.working || state.looking || !!state.removing, onclick: () => send('check') }, 'Check for updates'),
  ]);
  const errors = Object.entries(state.errors || {});
  part('notes', frame.notes, [said, wentOut, state.may, errors, state.waits, state.removing, state.removal, overAMinute()], () => [
    state.removal && goingOn(),
    wentOut && el('p.note.bad', { role: 'alert' }, 'patchbreech does not answer. Its service may be stopped. This page tries again every few seconds.'),
    said && el('p.note.bad', { role: 'alert' }, said),
    !state.may && el('p.note', null, 'You can look here and not change anything. To make changes, open patchbreech from its icon, or run "patchbreech home open".'),
    state.waits && el('p.note', null, 'Automatic installation is waiting because ' + state.waits + '. It goes on by itself afterward; what you install yourself does not wait.'),
    errors.map(([kind, why]) => el('p.note', null, 'Not everything could be checked: ' + kind + ': ' + why)),
  ]);
  frame.notes.hidden = !frame.notes.childNodes.length;
  count();
  ({ updates: drawUpdates, software: drawSoftware, security: drawSecurity, history: drawHistory, settings: drawSettings })[view](f);
}

function show(id) {
  view = id;
  said = '';
  frame.view.replaceChildren();
  frame.view.className = 'view';
  frame.inside = null;
  fox = null;
  draw();
}

// A number that a name always gives, so that a patch hangs the same way
// each time.
function lot(name, n) {
  let h = 2166136261;
  for (const c of name + n) h = Math.imul(h ^ c.charCodeAt(0), 16777619);
  return ((h ^ (h >>> 15)) >>> 0) / 4294967296;
}

function drawUpdates(f) {
  if (!frame.inside) {
    frame.inside = { quilt: el('div.quilt', { role: 'group', 'aria-label': 'Installed software' }), over: el('div.over', { 'aria-live': 'polite' }), head: el('div.head'), list: el('div.list.scroll'), foot: el('div.foot'), patches: new Map() };
    const i = frame.inside;
    frame.view.replaceChildren(el('div.split', null,
      el('div.left', null, i.quilt, i.over, el('div.key', null, el('span', null, 'Larger patch: broader scope of access'),
        [3, 2, 1].map((g) => el('span', null, sign(g, 18), GRADES[g])),
        Object.entries(KINDS).map(([k, [name]]) => el('span', null, el('i.swatch.k-' + k + '.w-' + k), name)))),
      el('div.right', null, i.head, i.list, i.foot)));
  }
  const i = frame.inside;
  drawQuilt(i, f);
  i.over.textContent = over || 'Each patch is an installed application. Patches with a symbol have an update. Select one for details.';

  const none = !f.wait.length, whole = f.told ? f.good === f.work.keys.length && none : none && !!state.looked && !state.restart;
  const mode = f.working ? 'runs' : state.looking ? 'turns' : whole ? 'whole' : 'waits';
  // How long one installation takes is not known: the thread creeps toward
  // the next mark and is there when the installation is.
  const share = f.working ? (f.over + (f.now ? 0.85 : 0)) / f.work.keys.length : f.told ? f.over / f.work.keys.length : whole ? 1 : 0;
  if (!fox || foxMode !== mode) { fox = ring(mode, f.working ? f.over / f.work.keys.length : share, '0s'); foxMode = mode; delete parts.head; }
  part('head', i.head, [mode, f.now && f.now.key, f.together, f.wait.length, f.over, f.told, state.looking, !state.looked, state.host, state.restart, state.once && state.once.at + state.once.keys.length], () => {
    const safe = f.wait.filter((u) => u.security).length, failed = f.told ? f.work.keys.filter((k) => f.work.state[k] !== 'installed').length : 0;
    const headline = f.working ? (f.closing ? 'Checking what was installed' : 'Installing ' + (f.now ? one(f) : '')) : state.looking && !state.looked ? 'Checking this computer' : f.told ? (failed ? many(f.good, 'update') + ' installed, ' + failed + ' not' : 'All chosen updates installed') : none ? (state.restart ? 'Restart required' : state.looked ? 'Up to date' : 'Not checked yet') : many(f.wait.length, 'update') + ' available';
    const under = f.working ? (f.closing ? 'Almost done. You can keep using the computer.' : (f.together > 1 ? 'They are installed together, which can take a while' : Math.min(f.over + 1, f.work.keys.length) + ' of ' + f.work.keys.length) + '. You can keep using the computer.') : state.looking ? 'This takes a minute or two.' : f.told ? (state.restart ? 'Restart required to finish.' : failed ? 'See History for what went wrong.' : 'No restart required.') : state.once ? 'Scheduled for ' + dayTime(state.once.at) + ': ' + many(state.once.keys.length, 'update') + '.' : safe ? many(safe, 'security update') + '.' : none ? (state.restart ? 'A restart finishes what is installed.' : !state.looked ? 'The check for updates starts in a moment.' : 'No update is waiting on ' + (state.host || 'this computer') + '.') : 'No security updates.';
    return [fox, el('div', null, el('h1' + (headline.length > 26 ? '.long' : ''), null, headline), el('p', { 'aria-live': 'polite' }, under))];
  });
  requestAnimationFrame(() => requestAnimationFrame(() => fox && fox.move(share, f.working && f.now ? '90s' : '1.2s')));

  part('list', i.list, [f.rows, f.work && f.work.state, f.working, f.told, [...off], open, state.may], () => f.rows.map((u) => row(u, f)));
  part('foot', i.foot, [picking, state.once && state.once.at, safeOnly(f), f.working, f.told, f.picked.length, f.wait.length, f.held.length, f.boots.length, state.may, state.restart, state.looking, state.removing, f.work && f.work.stopping], () => [
    state.may && !f.working && !!f.wait.length && el('button.big', { type: 'button', 'data-k': 'go', disabled: !f.picked.length || state.looking || !!state.removing, onclick: () => send('install', { keys: f.picked.map((u) => u.key) }) },
      !f.picked.length ? 'No updates selected' : f.wait.length === 1 ? 'Install update' : f.picked.length === f.wait.length ? 'Install all ' + f.wait.length : 'Install ' + f.picked.length + ' selected'),
    // Two ways to choose: the security updates alone, or none, to tick one's own.
    state.may && !f.working && !!f.wait.length && el('div.pair', null,
      f.wait.length > 1 && f.wait.some((u) => u.security) && f.wait.some((u) => !u.security) && el('button.btn', { type: 'button', 'data-k': 'safe', onclick: () => { const only = safeOnly(f); off = new Set(only ? [] : f.wait.filter((u) => !u.security).map((u) => u.key)); draw(); } }, safeOnly(f) ? 'Select all updates' : 'Security updates only'),
      f.wait.length > 1 && el('button.btn', { type: 'button', 'data-k': 'own', onclick: () => { off = new Set(readyMade(f) ? f.wait.map((u) => u.key) : []); draw(); } }, readyMade(f) ? 'Custom selection' : 'Select all updates'),
      // The updates that are ticked, at one time of one's choosing.
      el('button.btn', { type: 'button', 'data-k': 'later', disabled: !state.once && !f.picked.length, onclick: () => { if (state.once) send('once', {}); else { picking = !picking; draw(); } } }, state.once ? 'Cancel schedule' : 'Schedule')),
    state.may && !f.working && picking && !state.once && el('div.pair.at', null,
      el('input.field', { type: 'datetime-local', 'data-k': 'when', 'aria-label': 'Install at', value: tomorrow(), min: local(new Date()), max: local(new Date(Date.now() + 30 * 864e5)) }),
      el('button.btn.set', { type: 'button', 'data-k': 'set', onclick: async (e) => { const v = e.target.parentNode.querySelector('input').value; if (v && await send('once', { at: new Date(v).toISOString(), keys: f.picked.map((u) => u.key) })) { picking = false; draw(); } } }, 'Set')),
    state.may && f.working && el('button.big.halt', { type: 'button', 'data-k': 'stop', onclick: () => send('stop') }, 'Stop after current update'),
    state.may && state.restart && !f.working && el('button.big.good', { type: 'button', 'data-k': 'boot', onclick: async () => { if (await send('restart')) { said = 'The computer restarts in one minute. Save your work.'; draw(); } } }, 'Restart now'),
    !!f.boots.length && !f.working && !f.told && el('p.quiet', null, many(f.boots.length, 'update') + ' installed, waiting for a restart.'),
    !!f.held.length && !f.working && el('p.quiet', null, many(f.held.length, 'update') + ' excluded, skipped or held back. See Software.'),
    el('div.links', null, state.may && el('button.link', { type: 'button', 'data-k': 'check2', disabled: f.working || state.looking || !!state.removing, onclick: () => send('check') }, 'Check for updates'),
      el('button.link', { type: 'button', 'data-k': 'full', onclick: full }, 'Open the full window')),
  ]);
}

// What is being installed: one update by its name, or how many together.
const one = (f) => (f.together > 1 ? many(f.together, 'update') : f.now.title);

// Whether the security updates are selected and nothing else is.
const safeOnly = (f) => f.wait.every((u) => !off.has(u.key) === u.security);

function row(u, f) {
  const ran = (f.working || f.told) && f.work.keys.includes(u.key), how = ran ? f.work.state[u.key] : '';
  const isOpen = open === u.key, change = u.from && u.to ? u.from + ' to ' + u.to : '';
  const word = { installed: 'Installed', installing: 'Installing', pending: f.told ? 'Not installed' : 'Pending', failed: 'Failed', unconfirmed: 'Not confirmed', blocked: 'Held back', left: 'Left' }[how] || (u.exploited.length && 'Exploited in the wild') || change || (u.security ? 'Security' : '');
  const tone = how === 'installed' ? 'good' : how === 'installing' ? 'now' : how && how !== 'pending' ? '2' : how ? 'off' : u.grade;
  return el('div.row', null,
    el('div.line', null, sign(u.grade, 20),
      state.may && el('input', { type: 'checkbox', 'data-k': 'pick ' + u.key, 'aria-label': u.title, checked: ran || !off.has(u.key), disabled: f.working || ran, onchange: () => { off.has(u.key) ? off.delete(u.key) : off.add(u.key); draw(); } }),
      el('button.open', { type: 'button', 'data-k': 'open ' + u.key, 'aria-expanded': String(isOpen), onclick: () => { open = isOpen ? '' : u.key; draw(); if (!isOpen) reveal(u.key, 'nearest'); } }, el('b', null, u.title), el('span.tone-' + tone, null, word))),
    ran && f.told && f.work.why && f.work.why[u.key] && el('div.more', null, el('span', null, f.work.why[u.key])),
    isOpen && el('div.more', null,
      el('span', null, risk(u)),
      !!u.cves.length && el('span', null, u.cves.join(', ')),
      el('span.quiet', null, [change && 'Version ' + change + '.', { always: 'Restart required.', may: 'A restart may be required.', never: 'No restart required.', pending: 'Installed. Restart pending.' }[u.restart], u.title !== u.name && 'Listed as ' + u.name + '.', 'Source: ' + u.provider + '.'].filter(Boolean).join(' ')),
      state.may && !f.working && !ran && el('div.acts', null,
        el('button.btn.go', { type: 'button', 'data-k': 'only', onclick: () => send('install', { keys: [u.key] }) }, 'Install this update'),
        el('button.btn', { type: 'button', 'data-k': 'skip', onclick: () => send('skip', { key: u.key }) }, 'Skip this version'),
        el('button.btn', { type: 'button', 'data-k': 'never', onclick: () => send('policy', { key: u.key, way: 'excluded' }) }, 'Exclude from updates'),
        uninstallOf(programs.find((p) => p.removable && p.updates.includes(u.key))))));
}

function risk(u) {
  if (!u.security && !u.exploited.length) return 'Feature or bug-fix update. The publisher does not call it a security update.';
  const worst = u.severity ? ' Highest severity: ' + u.severity[0].toUpperCase() + u.severity.slice(1) + '.' : '';
  const used = u.exploited.length ? ' Exploited in the wild, by the list of the US agency CISA: ' + u.exploited.join(', ') + '. Install this update first.' : '';
  return (u.cves.length ? 'Fixes ' + many(u.cves.length, 'known vulnerability', 'known vulnerabilities') + '.' : 'Security update. The publisher does not list the vulnerabilities.') + worst + likely(u) + used;
}

function likely(u) {
  if (!u.likelihood) return '';
  const p = 100 * u.likelihood;
  return ' Likelihood of an attack in the next 30 days: ' + (p < 1 ? 'under 1%' : p > 99 ? 'over 99%' : Math.round(p) + '%') + ' (EPSS).';
}

function drawQuilt(i, f) {
  const by = new Map(state.updates.map((u) => [u.key, u]));
  const total = programs.reduce((n, p) => n + SPANS[p.area][0] * SPANS[p.area][1], 0);
  const columns = Math.min(16, Math.max(8, Math.round(Math.sqrt(total * 1.2)))), rows = Math.max(1, Math.ceil(total / columns));
  i.quilt.style.gridTemplateColumns = 'repeat(' + columns + ',minmax(0,1fr))';
  i.quilt.style.gridTemplateRows = 'repeat(' + rows + ',minmax(0,1fr))';
  const keep = new Set();
  for (const [place, p] of programs.entries()) {
    keep.add(p.key);
    let e = i.patches.get(p.key);
    if (!e) {
      const seam = el('svg.seam', { 'aria-hidden': 'true' });
      seam.append(el('rect', { width: '100%', height: '100%' }));
      e = { name: el('span.name' + (p.name.split(/[ -]/).some((w) => w.length > 9) ? '.tight' : '')), cloth: el('span.cloth'), at: null };
      e.box = el('button.patch', { type: 'button', onclick: () => pickPatch(p.key), onmouseenter: () => hover(p.key), onfocus: () => hover(p.key),
        '--from': ['0 0', '100% 0', '0 100%', '50% 0', '100% 100%'][Math.floor(lot(p.key, 1) * 5)], '--rest': (lot(p.key, 2) < 0.5 ? -1 : 1) * (1 + lot(p.key, 3) * 1.4) + 'deg',
        '--w': 0.3 + lot(p.key, 4) * 0.5 + 'deg', '--t': 4 + lot(p.key, 5) * 4 + 's', '--d': -lot(p.key, 6) * 6 + 's' }, el('span.tilt', null, e.cloth), seam);
      e.box.style.gridColumn = 'span ' + SPANS[p.area][0];
      e.box.style.gridRow = 'span ' + SPANS[p.area][1];
      i.patches.set(p.key, e);
      i.quilt.append(e.box);
    }
    e.box.style.order = place;
    const mine = p.updates.map((k) => by.get(k)).filter(Boolean), gone = (u) => f.working && f.work.state[u.key] === 'installed', loose = mine.filter((u) => u.way !== 'excluded' && !u.skipped && !gone(u));
    const works = f.working && f.work.keys.some((k) => p.updates.includes(k) && f.work.state[k] === 'installing');
    const sewn = f.work && (f.working || f.told) && (mine.some(gone) || f.work.of.some((u) => u.title === p.name && f.work.state[u.key] === 'installed'));
    const grade = loose.length ? Math.max(...loose.map((u) => u.grade)) : 0;
    const about = grade ? (works ? 'Installing' : loose.length > 1 ? loose.length + ' updates' : p.area < 4 && grade === 1 ? 'Update available' : GRADES[grade]) : mine.length && !mine.every(gone) ? 'Excluded' : p.parts.length ? many(p.parts.length, 'package') : '';
    const at = [grade, works, sewn, about].join('|');
    p.about = p.name + (p.version ? ' ' + p.version : '') + (grade ? ': ' + (loose.length > 1 ? loose.length + ' updates available, the most serious: ' + GRADES[grade] : GRADES[grade] + ' available') : mine.length && !mine.every(gone) ? ' is excluded from updates or skipped' : p.no_source ? ' has no known update source, so its status cannot be checked' : p.parts.length ? ': ' + many(p.parts.length, 'package') + ', up to date' : ' is up to date') + '. Scope: ' + KINDS[p.kind][1] + '.';
    if (e.at === at) continue;
    e.at = at;
    e.box.className = 'patch a' + p.area + ' k-' + p.kind + (grade ? ' g' + grade : '') + (grade && !works ? ' loose' : '') + (works ? ' now' : '') + (sewn ? ' sewn' : '');
    e.cloth.className = 'cloth w-' + p.kind;
    e.box.setAttribute('aria-label', p.about);
    e.name.replaceChildren(p.name, about && p.area > 1 ? el('small', null, about) : '');
    e.cloth.replaceChildren(...[grade ? patchSign(grade) : null, e.name].filter(Boolean));
  }
  for (const [key, e] of i.patches) if (!keep.has(key)) { e.box.remove(); i.patches.delete(key); }
  const blanks = rows * columns - total, there = i.quilt.querySelectorAll('.blank');
  for (const b of [...there].slice(Math.max(0, blanks))) b.remove();
  for (let n = there.length; n < blanks; n++) { const b = el('span.blank', { 'aria-hidden': 'true' }); b.style.order = 99999; i.quilt.append(b); }
}

function patchSign(grade) {
  const s = sign(grade, 17);
  s.children[0].setAttribute('fill', { 3: '#fff3ec', 2: '#1d0f04', 1: '#1c1505' }[grade]);
  s.children[1].setAttribute('stroke', COLORS[grade]);
  return s;
}

function hover(key) {
  const p = programs.find((x) => x.key === key);
  over = p ? p.about : '';
  if (frame.inside && frame.inside.over) frame.inside.over.textContent = over;
}

// The button that leads to a program's row with the question open.
function uninstallOf(p) {
  return p && state.may && el('button.btn', { type: 'button', 'data-k': 'un', onclick: () => { find = p.name; filter = 'All'; asking = p.key; show('software'); } }, 'Uninstall ' + p.name);
}

// reveal brings the row of an update, with its details, into what the list
// shows: a row that opens below the edge looks as if nothing had happened.
function reveal(key, block) {
  const b = document.querySelector('[data-k="' + CSS.escape('open ' + key) + '"]');
  if (b) b.closest('.row').scrollIntoView({ block });
}

// readyMade says that the ticks are one of the two ready-made choices, all or
// the security updates alone, and not somebody's own.
function readyMade(f) { return f.picked.length === f.wait.length || safeOnly(f); }

function pickPatch(key) {
  const p = programs.find((x) => x.key === key), u = state.updates.find((x) => p.updates.includes(x.key) && x.way !== 'excluded' && !x.skipped);
  if (u) { open = u.key; draw(); reveal(u.key, 'start'); return; }
  find = p.name;
  filter = 'All';
  show('software');
}

function drawSoftware() {
  if (!frame.inside) {
    frame.inside = { bar: el('div.bar'), list: el('div.scroll.view') };
    frame.view.replaceChildren(el('div.stack', null, frame.inside.bar, frame.inside.list));
  }
  const by = new Map(state.updates.map((u) => [u.key, u]));
  const of = (p) => p.updates.map((k) => by.get(k)).filter(Boolean);
  const waits = (p) => of(p).some((u) => u.way !== 'excluded' && !u.skipped);
  const kinds = { All: () => true, 'Update available': waits, 'Drivers and firmware': (p) => p.kind === 'driver', Excluded: (p) => p.way === 'excluded' || of(p).some((u) => u.way === 'excluded' || u.skipped), 'Unknown source': (p) => p.no_source };
  part('bar', frame.inside.bar, [filter, find, programs.length, state.updates], () => [
    el('input.field', { type: 'search', 'data-k': 'find', value: find, placeholder: 'Search by name or publisher', 'aria-label': 'Search by name or publisher', oninput: (e) => { find = e.target.value; draw(); } }),
    Object.entries(kinds).map(([name, is]) => el('button.btn' + (filter === name ? '.on' : ''), { type: 'button', 'data-k': 'f ' + name, 'aria-pressed': String(filter === name), onclick: () => { filter = name; draw(); } }, name + ' ', el('span.quiet', null, String(programs.filter(is).length)))),
  ]);
  const want = find.trim().toLowerCase(), worst = (p) => (waits(p) ? Math.max(...of(p).map((u) => u.grade)) : 0);
  const list = programs.filter(kinds[filter]).filter((p) => !want || (p.name + ' ' + p.maker + ' ' + p.parts.join(' ')).toLowerCase().includes(want)).sort((a, b) => worst(b) - worst(a) || a.name.localeCompare(b.name));
  const working = !!state.removing || (!!state.work && !state.work.done);
  part('software', frame.inside.list, [list, state.updates, shown, state.may, sourcing, sourceSaid, asking, state.removing, working, history.entries[0], state.left, [...ticked]], () => [state.left.map(leftBehind), list.length ? list.map((p) => {
    const mine = of(p), g = worst(p), skipped = mine.filter((u) => u.skipped), held = mine.find((u) => u.blocked);
    const old = p.kind === 'system' && state.support && state.support.state === 'ended';
    const word = p.way === 'excluded' ? 'Excluded' : held ? (held.restart === 'pending' ? 'Restart required' : 'Held back') : old && !g ? 'Out of support' : g ? (g > 1 ? 'Security update available' : 'Update available') : skipped.length ? 'Version ' + skipped[0].to + ' skipped' : p.no_source ? 'Cannot be checked' : 'Up to date';
    const going = state.removing === p.name, last = history.entries.find((e) => e.provider + '|' + e.name === p.key);
    return el('div.prog', null,
      el('i.swatch.k-' + p.kind + '.w-' + p.kind + (g ? '.g' + g : ''), { 'aria-hidden': 'true' }),
      el('div', null, el('b', null, p.name), p.maker && el('small', null, p.maker)),
      el('span', null, KINDS[p.kind][0]), el('span', null, p.version),
      el('span.tone-' + (going ? 'now' : p.way === 'excluded' || (p.no_source && !g) ? 'off' : old && !g ? '3' : g === 1 ? 'now' : g ? g : 'good'), { title: held ? held.blocked : undefined }, going ? 'Uninstalling' : word),
      el('div.acts', null, el('div.ways', { role: 'group', 'aria-label': 'Update policy for ' + p.name },
        !!p.parts.length && el('button.btn', { type: 'button', 'data-k': 'parts ' + p.key, 'aria-expanded': String(shown === p.key), onclick: () => { shown = shown === p.key ? '' : p.key; draw(); } }, shown === p.key ? 'Hide' : 'Show ' + p.parts.length),
        p.way && state.may && WAYS.map(([way, name]) => el('button.btn' + (p.way === way ? '.on' : ''), { type: 'button', 'data-k': way + ' ' + p.key, 'aria-pressed': String(p.way === way), onclick: () => send('policy', { key: p.key, way }) }, name))),
        !!skipped.length && state.may && el('button.btn', { type: 'button', 'data-k': 'unskip ' + p.key, onclick: () => send('skip/back', { key: skipped[0].key }) }, 'Offer again'),
        (p.sourceable || p.source) && state.may && el('button.btn', { type: 'button', 'data-k': 'src ' + p.key, 'aria-expanded': String(sourcing === p.key), onclick: () => { sourcing = sourcing === p.key ? '' : p.key; sourceAt = p.source; sourceSaid = null; draw(); } }, p.source ? 'Update source' : 'Set update source'),
        p.removable && state.may && el('button.btn', { type: 'button', 'data-k': 'un ' + p.key, 'aria-expanded': String(asking === p.key), disabled: working, onclick: () => { asking = asking === p.key ? '' : p.key; draw(); } }, 'Uninstall')),
      sourcing === p.key && el('div.ask.plain', { role: 'group', 'aria-label': 'Update source of ' + p.name },
        el('label', null, "Publisher's download page", el('input.field', { type: 'url', 'data-k': 'src-at', value: sourceAt, placeholder: 'https://example.com/downloads', oninput: (e) => { sourceAt = e.target.value; if (sourceSaid) { sourceSaid = null; draw(); } } })),
        el('span', { 'aria-live': 'polite' }, !sourceSaid ? 'The page that links to the installer, or the project on GitHub.' : sourceSaid === 'looking' ? 'Checking the page.' : sourceSaid.error ? sourceSaid.error :
          'Version ' + sourceSaid.version + ' found. Installed: ' + sourceSaid.installed + '. ' + (sourceSaid.signer ? 'A download is installed only when it is signed by ' + sourceSaid.signer.replace(/\.$/, '') + '.' : 'A download is installed only when it has the checksum GitHub keeps of it.')),
        el('button.btn', { type: 'button', 'data-k': 'src-try', disabled: sourceSaid === 'looking', onclick: () => sourceAt.trim() ? lookAt(p.key) : (sourceSaid = { error: 'Enter the address of the page first.' }, draw()) }, 'Test'),
        sourceSaid && sourceSaid.version && el('button.btn.go', { type: 'button', 'data-k': 'src-keep', onclick: async () => { sourceSaid = 'looking'; draw(); if (await send('source/keep', { key: p.key, address: sourceAt })) sourcing = ''; sourceSaid = null; draw(); } }, 'Save'),
        p.source && el('button.btn', { type: 'button', 'data-k': 'src-drop', onclick: async () => { if (await send('source/drop', { key: p.key })) sourcing = ''; draw(); } }, 'Remove')),
      asking === p.key && !working && el('div.ask', { role: 'group', 'aria-label': 'Uninstall ' + p.name },
        el('span', null, 'Uninstall ' + p.name + (p.version ? ' ' + p.version : '') + '? ' + (/^win(dows|get)\|/.test(p.key) ? 'If its uninstaller has a question, it opens on your screen. ' : '') + 'What it leaves behind is shown afterward, for you to keep or delete.'),
        el('button.btn.bad', { type: 'button', 'data-k': 'un-yes', onclick: () => { asking = ''; send('uninstall', { key: p.key }); } }, 'Uninstall'),
        el('button.btn', { type: 'button', 'data-k': 'un-no', onclick: () => { asking = ''; draw(); } }, 'Cancel')),
      !going && last && last.why === 'uninstall' && last.status === 'canceled' && el('div.ask', null, 'The uninstall was canceled. The program is still installed.'),
      !going && last && last.why === 'uninstall' && last.status === 'failed' && el('div.ask.tone-2', null, 'It could not be uninstalled: ' + (last.detail || 'the uninstaller did not say why') + ' History has what it printed.'),
      held && el('div.parts', null, held.blocked),
      shown === p.key && el('div.parts', null, p.parts.map((x) => el('div', null, x))));
  }) : el('p.quiet', null, history.entries[0] && history.entries[0].status === 'removed' && history.entries[0].title.toLowerCase() === want
    ? history.entries[0].title + ' was uninstalled. History has the entry' + (['winget', 'msstore'].includes(history.entries[0].provider) ? ', and a way to install it again.' : '.') : 'No matching software. Clear the search or select All.')]);
}

// What a program that was uninstalled left behind. Nothing is ticked before somebody does.
let ticked = new Set();
function leftBehind(l) {
  const mine = l.folders.map((f) => l.key + '|' + f.path), chosen = mine.filter((x) => ticked.has(x));
  const close = async (path, body) => { if (await send(path, body)) { mine.forEach((x) => ticked.delete(x)); draw(); } };
  return el('div.left-behind', { role: 'group', 'aria-label': 'Left behind by ' + l.title },
    el('b', null, l.title + ' was uninstalled and left ' + many(l.folders.length, 'folder') + ' behind'),
    l.folders.map((f, i) => el('label', null,
      state.may && el('input', { type: 'checkbox', 'data-k': 'left ' + mine[i], checked: ticked.has(mine[i]), onchange: () => { ticked.has(mine[i]) ? ticked.delete(mine[i]) : ticked.add(mine[i]); draw(); } }),
      el('span', null, f.path), el('small', null, many(f.files, 'file') + ', ' + bytes(f.size)))),
    state.may && el('div.pair', null,
      el('button.btn.bad', { type: 'button', 'data-k': 'left-go ' + l.key, disabled: !chosen.length, onclick: () => close('left/delete', { key: l.key, keys: l.folders.map((f) => f.path).filter((path) => ticked.has(l.key + '|' + path)) }) }, 'Delete selected for good'),
      el('button.btn', { type: 'button', 'data-k': 'left-keep ' + l.key, onclick: () => close('left/keep', { key: l.key }) }, 'Keep all')));
}
const bytes = (n) => { for (const u of ['bytes', 'KB', 'MB']) { if (n < 1000) return (n < 10 && u !== 'bytes' ? n.toFixed(1) : Math.round(n)) + ' ' + u; n /= 1000; } return n.toFixed(1) + ' GB'; };

function drawSecurity(f) {
  if (!frame.inside) { frame.inside = el('div.two.scroll'); frame.view.replaceChildren(frame.inside); }
  const holes = state.updates.filter((u) => u.security);
  const life = state.support;
  part('security', frame.inside, [holes, f.working, state.may, life && life.text, !state.looked, state.looking], () => [
    el('div', null, el('h2', null, holes.length ? many(holes.length, 'security update') + ' not installed' : state.looked ? 'No security update is waiting' : state.looking ? 'Checking for security updates' : 'Not checked yet'),
      holes.map((u) => el('div.item', null, el('div', null, el('b', null, u.title), el('p', null, risk(u) + (u.way === 'excluded' ? ' Excluded from updates.' : u.skipped ? ' This version is skipped.' : '')), u.blocked && el('p', null, u.blocked)),
        state.may && !f.working && u.way !== 'excluded' && !u.skipped && !u.blocked && el('button.btn.go', { type: 'button', 'data-k': 'fix ' + u.key, onclick: async () => { if (await send('install', { keys: [u.key] })) show('updates'); } }, 'Install update')))),
    life && el('div', null, el('h2', null, life.state === 'ended' ? 'This system is out of support' : life.state === 'ending' ? 'Support for this system ends soon' : 'Support for this system'),
      el('div.item', null, el('div', null, el('b', null, life.system || state.system), el('p.tone-' + (life.state === 'ended' ? '3' : life.state === 'ending' ? '2' : 'off'), null, life.text),
        life.state === 'ended' && el('p', null, 'It gets no more security updates from its publisher. Updates of the programs on it are still installed.'),
        el('p', null, 'patchbreech knows this of operating systems, not of single programs.')))),
  ]);
}

function drawHistory() {
  if (!frame.inside) { frame.inside = el('div.scroll'); frame.inside.style.height = '100%'; frame.view.replaceChildren(frame.inside); }
  part('history', frame.inside, [history, shown, asking, state.removing, state.may, programs.length, state.work && state.work.done], () => {
    if (!history.entries.length) return [el('p.quiet', null, 'Nothing has been installed yet.')];
    const runs = [];
    for (const e of history.entries) {
      if (!runs.length || runs[runs.length - 1][0].run !== e.run) runs.push([]);
      runs[runs.length - 1].push(e);
    }
    const why = { asked: 'Installed manually', once: 'Installed at the time you chose', schedule: 'Installed on schedule', security: 'Security updates, installed automatically', uninstall: 'Uninstall, started manually', reinstall: 'Installed again', rollback: 'Rolled back' };
    const words = { installed: 'Installed', failed: 'Failed', unconfirmed: 'Not confirmed', blocked: 'Held back', left: 'Left', canceled: 'Canceled', removed: 'Uninstalled', reinstalled: 'Installed again', rolledback: 'Rolled back' };
    const fine = ['installed', 'removed', 'reinstalled', 'rolledback'], busy = !!state.removing || (!!state.work && !state.work.done);
    // Only the last thing that happened to a program can be undone, and only while it is away.
    const last = (e) => ['winget', 'msstore'].includes(e.provider) && state.may && history.entries.find((x) => x.provider === e.provider && x.name === e.name) === e, there = (e) => programs.some((p) => p.key === e.provider + '|' + e.name);
    const back = (e) => e.status === 'removed' && last(e) && !there(e), undo = (e) => e.provider === 'winget' && e.status === 'installed' && !!e.from && last(e) && there(e);
    return [runs.map((run, i) => el('div.day', null, (!i || day(new Date(runs[i - 1][0].at)) !== day(new Date(run[0].at))) && el('h2', null, day(new Date(run[0].at))), el('p.quiet', null, why[run[0].why] + ' at ' + time(new Date(run[0].at)) + '.'),
      run.map((e, n) => {
        const id = e.run + ' ' + e.provider + ' ' + e.name + n, bad = !fine.includes(e.status), isOpen = shown === id;
        return el('div', null, el('div.entry', null, el('b', null, e.title || e.name), el('span.to', null, e.from && e.to ? e.from + ' to ' + e.to : e.from || ''),
          el('span.how.tone-' + (bad ? '2' : 'good'), null, words[e.status] + (e.cves && !bad ? '. ' + many(e.cves, 'vulnerability', 'vulnerabilities') + ' fixed' : '')),
          bad && el('button.btn', { type: 'button', 'data-k': id, 'aria-expanded': String(isOpen), onclick: () => { shown = isOpen ? '' : id; draw(); } }, 'Details'),
          back(e) && el('button.btn', { type: 'button', 'data-k': 're ' + id, disabled: busy, onclick: () => send('reinstall', { key: e.provider + '|' + e.name }) }, 'Reinstall'),
          undo(e) && el('button.btn', { type: 'button', 'data-k': 'ro ' + id, 'aria-expanded': String(asking === id), disabled: busy, onclick: () => { asking = asking === id ? '' : id; draw(); } }, 'Roll back')),
        asking === id && undo(e) && !busy && el('div.ask', { role: 'group', 'aria-label': 'Roll back ' + (e.title || e.name) },
          el('span', null, 'Go back to ' + e.from + '? ' + (e.title || e.name) + ' is uninstalled first and version ' + e.from + ' is installed in its place. ' + e.to + ' is skipped until a newer version is out.' + (e.security ? ' That version closed a security problem, which is open again afterward.' : '')),
          el('button.btn.bad', { type: 'button', 'data-k': 'ro-yes', onclick: () => { asking = ''; send('rollback', { key: 'winget|' + e.name }); } }, 'Roll back'),
          el('button.btn', { type: 'button', 'data-k': 'ro-no', onclick: () => { asking = ''; draw(); } }, 'Cancel')),
        isOpen && el('pre', { tabindex: 0 }, [e.detail, e.output].filter(Boolean).join('\n\n') || 'The installer said nothing.'));
      }))),
    history.all > history.entries.length && el('button.btn', { type: 'button', 'data-k': 'older', onclick: async () => { history.entries.push(...(await get('history?from=' + history.entries.length)).entries); draw(); } }, 'Show older')];
  });
}

function drawSettings() {
  if (!frame.inside) { frame.inside = el('div.scroll'); frame.inside.style.height = '100%'; frame.view.replaceChildren(frame.inside); }
  const p = state.schedule, set = (change) => send('schedule', { schedule: { ...p, ...change } });
  part('settings', frame.inside, [p, state.next, state.may, state.tell], () => {
    const pick = (what, choices) => el('div.set', null, el('span.what', null, what), choices.map(([name, on, change, full]) =>
      el('button.btn' + (on ? '.on' : ''), { type: 'button', 'data-k': what + name, 'aria-pressed': String(on), 'aria-label': full, disabled: !state.may, onclick: () => set(change) }, name)));
    const at = (what, name, note) => el('div.set', null, el('span.what', null, what), el('input.field', { type: 'time', 'data-k': name, 'aria-label': what, value: p[name], disabled: !state.may, onchange: (e) => e.target.value && set({ [name]: e.target.value }) }), note && el('span.quiet', null, note));
    const tick = (name, words) => el('label.tick', null, el('input', { type: 'checkbox', 'data-k': name, checked: p[name], disabled: !state.may, onchange: () => set({ [name]: !p[name] }) }), words);
    const weekly = p.every === 'week' || p.every === 'two', timed = p.mode === 'plan' || (p.mode === 'safe' && p.security === 'plan'), next = new Date(state.next);
    const say = p.mode === 'off' ? 'Automatic updates are off. Updates are listed and installed only when you choose.' : p.mode === 'now' ? 'Updates are installed as soon as they are found.' :
      p.mode === 'safe' ? (timed ? 'Next run: ' + day(next) + ' at ' + time(next) + ', security updates only.' : 'Security updates are installed as soon as they are found.') + ' Everything else waits for you.' :
      'Next run: ' + day(next) + ' at ' + time(next) + '.' + (p.security === 'now' ? ' Security updates are installed immediately.' : '');
    return el('div.settings', null, el('h2', null, 'Automatic updates'),
      pick('Install', [['On a schedule', p.mode === 'plan', { mode: 'plan' }], ['As soon as available', p.mode === 'now', { mode: 'now' }], ['Security updates only', p.mode === 'safe', { mode: 'safe', security: p.security === 'day' ? 'plan' : p.security }], ['Off', p.mode === 'off', { mode: 'off' }, 'Off, manual only']]),
      p.mode === 'safe' && pick('When', [['Immediately', p.security === 'now', { security: 'now' }], ['On a schedule', p.security === 'plan', { security: 'plan' }]]),
      timed && pick('Repeat', [['day', 'Daily'], ['week', 'Weekly'], ['two', 'Every 2 weeks'], ['month', 'Monthly']].map(([k, name]) => [name, p.every === k, { every: k }])),
      timed && weekly && pick('Days', WEEK.map((n) => [DAYS[n].slice(0, 3), p.days.includes(n), { days: p.days.includes(n) ? p.days.filter((x) => x !== n) : [...p.days, n] }, DAYS[n]])),
      timed && p.every === 'month' && pick('Week', ['First', 'Second', 'Third', 'Fourth', 'Last'].map((name, n) => [name, p.nth === n + 1, { nth: n + 1 }])),
      timed && p.every === 'month' && pick('Day', WEEK.map((n) => [DAYS[n].slice(0, 3), p.day === n, { day: n }, DAYS[n]])),
      p.mode === 'plan' && pick('Security updates', [['Immediately', p.security === 'now', { security: 'now' }], ['Daily at the start time', p.security === 'day', { security: 'day' }], ['With other updates', p.security === 'plan', { security: 'plan' }]]),
      timed && [at('Start time', 'from'), at('Latest start', 'until', 'No new installation begins after this.'), tick('late', 'If a scheduled run was missed, run it after the next startup'), state.moments && tick('wake', 'Wake the computer for a scheduled run')],
      state.moments && p.mode !== 'off' && pick('Postpone while', [['screen', 'Full screen', 'A full-screen program is running'], ['microphone', 'Call', 'The microphone is in use'], ['battery', 'Battery', 'The computer is on battery power'], ['metered', 'Metered', 'The network connection is metered']].map(([k, name, title]) => [name, p.hold.includes(k), { hold: p.hold.includes(k) ? p.hold.filter((x) => x !== k) : [...p.hold, k] }, title])),
      el('p.note', { 'aria-live': 'polite' }, say),
      el('p.quiet', null, 'Drivers and firmware are installed only when you choose them, unless you set them to Automatic under Software.'),
      state.tell && [el('h2', null, 'Notifications'), el('div.set', null, el('span.what', null, 'Notify'),
        [['action', 'Only when action is required'], ['all', 'After every installation'], ['off', 'Off']].map(([k, name]) =>
          el('button.btn' + (state.tell === k ? '.on' : ''), { type: 'button', 'data-k': 'tell' + k, 'aria-pressed': String(state.tell === k), disabled: !state.may, onclick: () => send('tell', { tell: k }) }, name)))],
      el('p.quiet', null, 'patchbreech ' + state.version + (state.build ? ', build ' + state.build.slice(state.version.length + 1) : '') + '.'));
  });
}

// The first run: look, choose, done.
const FIRST = [
  ['Automatic (recommended)', '', { mode: 'plan' }],
  ['Security updates only', '', { mode: 'safe' }],
  ['Manual', 'patchbreech checks for updates and lists them. Nothing is installed without you.', { mode: 'off' }],
];
// The days and the time of the automatic way, chosen before anything is kept.
const plan = { days: [0], from: '03:00', wait: false }; // wait: security updates alone, on those days
const often = (days) => days.length === 7 ? 'every day' : 'on ' + [...days].sort(byWeek).map((d) => DAYS[d] + 's').join(', ').replace(/, ([^,]*)$/, ' and $1');
// A run begins nothing more three hours after its start; Settings can say otherwise.
const later = (t) => String((Number(t.slice(0, 2)) + 3) % 24).padStart(2, '0') + t.slice(2);

function firstRun() {
  const ready = !!state.looked && !state.looking, n = state.updates.length, safe = state.updates.filter((u) => u.security).length;
  const timed = first === 0 || (first === 1 && plan.wait), free = !timed || plan.days.length > 0;
  const at = free ? often(plan.days) + ' at ' + clock(plan.from) : '';
  const about = (k) => k === 2 ? FIRST[2][1] : k === first && !free ? 'Select at least one day.' :
    k === 0 ? 'Security updates immediately, everything else ' + (at || 'on the days you choose') + '. Asks before restarting.' :
    'Installed ' + (plan.wait && at ? at : 'immediately') + '. Other updates are listed, and you install them yourself.';
  // The small window is no place for choices: it says what was found and
  // sends the person to the full one.
  if (little.matches) {
    part('first', document.body, ['little', ready, n, said, wentOut], () => [titleBar(), el('div.first', null,
      el('div.side', null, ring(ready ? (n ? 'waits' : 'whole') : 'turns', ready ? 1 : 0, '0s')),
      el('div.talk', null,
        el('div', null, el('h1', null, !ready ? 'Checking this computer' : n ? many(n, 'update') + ' available' : 'Up to date'),
          el('p.under', { 'aria-live': 'polite' }, said || (!ready ? 'This takes a minute or two.' : safe ? many(safe, 'security update') + '.' : 'No security update is waiting.'))),
        el('p.quiet', null, 'Nothing is installed until you have chosen how updates are installed.'),
        el('button.big', { type: 'button', 'data-k': 'setup', onclick: full }, 'Set up patchbreech')))]);
    return;
  }
  part('first', document.body, [ready, n, first, said, wentOut, plan], () => [titleBar(), el('div.first', null,
    el('div.side', null, ring(ready ? (n ? 'waits' : 'whole') : 'turns', ready ? 1 : 0, '0s')),
    el('div.talk', null,
      el('div', null, el('h1', null, !ready ? 'Checking this computer' : n ? many(n, 'update') + ' available' : 'Up to date'),
        el('p.under', { 'aria-live': 'polite' }, said || (!ready ? 'Reading the installed software and asking for updates. This takes a minute or two.' : many(programs.length, 'program') + ' checked. ' + (safe ? many(safe, 'security update') + '.' : 'No security update is waiting.')))),
      el('div', { role: 'radiogroup', 'aria-label': 'How updates are installed' }, FIRST.map(([name], k) => el('div.choice', null,
        el('label', null, el('input', { type: 'radio', name: 'way', 'data-k': 'way' + k, checked: first === k, onchange: () => { first = k; draw(); } }), el('span', null, el('b', null, name), el('br'),
          el('span.quiet', null, about(k)))),
        k === 1 && first === 1 && el('div.when', { role: 'group', 'aria-label': 'When' }, [['Immediately', false], ['On a schedule', true]].map(([word, wait]) => el('button.btn' + (plan.wait === wait ? '.on' : ''), { type: 'button', 'data-k': word, 'aria-pressed': String(plan.wait === wait), onclick: () => { plan.wait = wait; draw(); } }, word))),
        k === first && timed && el('div.when', { role: 'group', 'aria-label': 'Days and start time' }, WEEK.map((d) => { const full = DAYS[d], on = plan.days.includes(d); return el('button.btn' + (on ? '.on' : ''), { type: 'button', 'data-k': full, 'aria-label': full, 'aria-pressed': String(on), onclick: () => { plan.days = on ? plan.days.filter((x) => x !== d) : [...plan.days, d]; draw(); } }, full.slice(0, 3)); }),
          el('input.field', { type: 'time', 'data-k': 'from', 'aria-label': 'Start time', value: plan.from, onchange: (e) => { if (e.target.value) { plan.from = e.target.value; draw(); } } }))))),
      el('div.bar', null, el('button.big', { type: 'button', 'data-k': 'finish', disabled: !ready || !free, onclick: finish }, ready ? 'Finish' : 'Checking'), el('span.quiet', null, 'No account needed. The software inventory stays on this computer.'))))]);
}
async function finish() {
  const timed = first === 0 || (first === 1 && plan.wait), when = timed ? { every: 'week', days: [...plan.days].sort(), from: plan.from, until: later(plan.from) } : {};
  if (await send('schedule', { schedule: { ...state.schedule, ...FIRST[first][2], ...(first === 1 ? { security: plan.wait ? 'plan' : 'now' } : {}), ...when } }) && await send('setup')) host?.postMessage('grow');
}

refresh();
