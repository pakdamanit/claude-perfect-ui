// claude-perfect-ui · plan usage "fuel gauge" in the top bar + details panel (Preact)
// GET /usage: the 5-hour session and weekly windows Claude Code passes to its status line
// (saved by `claude-perfect-ui statusline`), with pace: elapsed = how much of the window has
// passed; ahead = used − elapsed (> 0: using it faster than it refills).
import { html, useStore, useState, useEffect, useRef, t, Icon } from './lib.js';

const FUEL = '<path d="M3 22V5a2 2 0 0 1 2-2h7a2 2 0 0 1 2 2v17"/><path d="M2 22h13M3 11h11"/><path d="M14 9h2a2 2 0 0 1 2 2v6a1.5 1.5 0 0 0 3 0V8l-3-3"/>';
const POLL = 20000;
const SUB = { five_hour: '5-hour rolling window' };
const level = used => used >= 85 ? 'bad' : used >= 60 ? 'mid' : 'ok';

// ---------- data: one shared poll for the gauge and the panel ----------
Store.define('usage', null);
let busy = false;
async function load(){
  if (busy) return; busy = true;
  const ctl = new AbortController(), to = setTimeout(() => ctl.abort(), 8000);
  try { const r = await fetch('/usage', { cache: 'no-store', signal: ctl.signal }); if (r.ok) Store.set('usage', await r.json()); }
  catch (e) {} finally { clearTimeout(to); busy = false; }
}
load(); setInterval(() => { if (document.visibilityState === 'visible') load(); }, POLL);
document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') load(); });

// ---------- formatting ----------
const loc = () => (lang === 'fa' ? 'fa-IR' : lang === 'ar' ? 'ar' : 'en-GB');
function when(ts){
  const d = new Date(ts * 1000), now = new Date(), day = 864e5;
  const d0 = new Date(d.getFullYear(), d.getMonth(), d.getDate()), n0 = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const diff = Math.round((d0 - n0) / day), hm = d.toLocaleTimeString(loc(), { hour: '2-digit', minute: '2-digit', hour12: false });
  if (diff === 0) return t('Today') + ' ' + hm;
  if (diff === 1) return t('Tomorrow') + ' ' + hm;
  return d.toLocaleDateString(loc(), { weekday: 'short' }) + ' ' + hm;
}
function ago(sec){
  const s = Math.max(0, Date.now() / 1000 - sec);
  if (s < 90) return t('just now');
  if (s < 5400) return Math.round(s / 60) + ' ' + t('min ago');
  if (s < 172800) return Math.round(s / 3600) + ' ' + t('h ago');
  return Math.round(s / 86400) + ' ' + t('days ago');
}
const pct = n => Math.round(n) + '%';
// at the current rate, when would this window run out? (only when that is before the reset)
function runsOut(w){
  if (!w.resets_at || !(w.elapsed > 2) || !(w.used > 0) || w.used >= 100) return 0;
  const start = w.resets_at - w.window, spent = Date.now() / 1000 - start;
  const at = start + spent * 100 / w.used;
  return at < w.resets_at ? at : 0;
}
const live = u => (u && u.windows || []).filter(w => !w.expired);
// the window closest to running out drives the gauge
const tightest = u => live(u).reduce((a, w) => (!a || w.used > a.used ? w : a), null);

// ---------- one bar: fill = used, yellow tick = where an even pace would be now ----------
function Bar({ w, small }){
  return html`<span class=${'ug-bar ' + level(w.used) + (small ? ' sm' : '')} aria-hidden="true">
    <i class="ug-fill" style=${'width:' + Math.min(100, w.used) + '%'}></i>
    ${w.elapsed !== undefined && html`<i class="ug-pace" style=${'inset-inline-start:' + w.elapsed + '%'}></i>`}
  </span>`;
}

function Row({ w }){
  const out = runsOut(w), a = w.ahead;
  const pace = a === undefined ? '' : Math.abs(a) < 3 ? t('On pace')
    : a > 0 ? pct(a) + ' ' + t('ahead of pace — using it faster than it refills') : pct(-a) + ' ' + t('under pace — you have room');
  return html`<div class="ug-row">
    <div class="ug-top"><span class="ug-name"><b>${t(w.key === 'five_hour' ? 'Session usage' : w.label)}</b>
      ${w.key === 'five_hour' ? html`<small>${t(SUB.five_hour)}</small>` : html`<span class="ug-tag">${t('Weekly')}</span>`}</span>
      <span class=${'ug-pct ' + level(w.used)}>${pct(w.used)} <small>${t('used')}</small></span></div>
    <${Bar} w=${w}/>
    <div class="ug-meta">
      ${w.resets_at && html`<span>${t('Resets')} ${when(w.resets_at)}</span>`}
      ${pace && html`<span class=${'ug-pacetxt ' + (a >= 3 ? 'ahead' : '')}>${pace}</span>`}
      ${out > 0 && html`<span class="ug-out">${t('At this pace it runs out')} ${when(out)}</span>`}
    </div>
  </div>`;
}

function Panel({ u }){
  const ws = live(u);
  return html`<div class="ug-pop" role="dialog" aria-label=${t('Plan usage')} dir=${lang === 'en' ? 'ltr' : 'rtl'} onClick=${e => e.stopPropagation()}>
    <div class="ug-head"><b>${t('Plan usage')}</b>${u && u.updated > 0 && html`<span>${t('Updated')} ${ago(u.updated)}</span>`}</div>
    ${ws.length ? ws.map(w => html`<${Row} w=${w}/>`)
      : html`<p class="ug-empty">${u && u.statusline === 'off'
        ? t('Not set up yet. Run install.sh again: it adds Claude Code’s status line, which passes the usage here.')
        : t('No usage yet. It shows after Claude’s next reply in a Claude.ai plan session (Pro / Max).')}</p>`}
    <div class="ug-foot"><span class="ug-key"><i class="ug-pace demo"></i>${t('even pace: where you would be if you spread usage over the whole window')}</span>
      <span>${t('From Claude Code’s status line.')}</span></div>
  </div>`;
}

export function UsageGauge(){
  useStore(['usage', 'lang']);
  const [open, setOpen] = useState(false);
  const ref = useRef(null);
  useEffect(() => {
    if (!open) return;
    load();
    const off = e => { if (ref.current && !ref.current.contains(e.target)) setOpen(false); };
    const esc = e => { if (e.key === 'Escape') setOpen(false); };
    document.addEventListener('click', off); document.addEventListener('keydown', esc);
    return () => { document.removeEventListener('click', off); document.removeEventListener('keydown', esc); };
  }, [open]);
  const u = Store.get('usage'), w = tightest(u);
  const left = w ? Math.max(0, 100 - w.used) : null;
  const tip = w ? t(w.key === 'five_hour' ? 'Session' : w.label) + ': ' + pct(left) + ' ' + t('left') + (w.ahead >= 3 ? ' · ' + t('ahead of pace') : '') : t('Plan usage');
  return html`<div class="ug-wrap" ref=${ref}>
    <button class=${'ug-btn tip-r' + (open ? ' tipoff' : '') + (w ? ' ' + level(w.used) : ' none') + (w && w.ahead >= 3 ? ' fast' : '')}
      aria-expanded=${String(open)} aria-haspopup="dialog" data-tip=${tip} aria-label=${tip}
      onClick=${e => { e.stopPropagation(); setOpen(o => !o); }}>
      <${Icon} d=${FUEL} size=${15}/>
      <span class="ug-tank" aria-hidden="true">
        <i class="ug-fill" style=${'width:' + (left === null ? 0 : left) + '%'}></i>
        ${w && w.elapsed !== undefined && html`<i class="ug-pace" style=${'inset-inline-start:' + (100 - w.elapsed) + '%'}></i>`}
      </span>
      <span class="ug-num">${left === null ? '—' : pct(left)}</span>
    </button>
    ${open && html`<${Panel} u=${u}/>`}
  </div>`;
}
