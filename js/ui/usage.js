// claude-perfect-ui · plan usage "fuel gauge" in the top bar + details panel (Preact)
// GET /usage: the 5-hour session, weekly and per-model weekly windows (status line + Claude Code's
// usage report), with pace: elapsed = how much of the window has passed; ahead = used − elapsed
// (> 0: using it faster than it refills). Also plan, weekly breakdown by app, extra usage.
import { html, useStore, useState, useEffect, useRef, t, Icon } from './lib.js';

const FUEL = '<path d="M3 22V5a2 2 0 0 1 2-2h7a2 2 0 0 1 2 2v17"/><path d="M2 22h13M3 11h11"/><path d="M14 9h2a2 2 0 0 1 2 2v6a1.5 1.5 0 0 0 3 0V8l-3-3"/>';
const POLL = 20000, POLL_OPEN = 15000;
// each other account gets its own color (by its place in the list) so its rows stand apart from main
const ACCT_COLORS = ['#a78bfa', '#38bdf8', '#f472b6', '#2dd4bf', '#fb923c'];
const acctColor = i => ACCT_COLORS[i % ACCT_COLORS.length];
const MAIN_COLOR = '#4ade80';
// which account the gauge and the panel's top section show: the one in use; the rest go below
function split(u, acct){
  if (!u) return { cur: null, curName: '', others: [] };
  const main = { ...u, id: 'main', name: t('Main') }, accts = u.accounts || [];
  const colored = accts.map((a, i) => ({ ...a, color: acctColor(i) }));
  const cur = acct && acct !== 'main' && colored.find(a => a.id === acct);
  if (!cur) return { cur: main, curName: '', others: colored };
  return { cur, curName: cur.name || cur.id, others: [{ ...main, color: MAIN_COLOR }, ...colored.filter(a => a !== cur)] };
}
// open / closed account sections in the panel, remembered across reloads
const OPEN_KEY = 'ug-acct-open';
const openSet = () => { try { return new Set(JSON.parse(localStorage.getItem(OPEN_KEY) || '[]')); } catch (e) { return new Set(); } };
// color by pace (where this rate ends up), not only by how full it is:
// ok = under pace (room) · pace = on pace (±5) · mid = 5–15 ahead · bad = 15+ ahead, runs out before
// the reset at this rate, or 85%+ used. Without pace data (no reset time): by how full it is.
function tone(w){
  if (!w) return 'none';
  if (w.used >= 85) return 'bad';
  if (w.ahead === undefined) return w.used >= 60 ? 'mid' : 'ok';
  if (w.ahead > 15 || runsOut(w) > 0) return 'bad';
  if (w.ahead > 5) return 'mid';
  return w.ahead >= -5 ? 'pace' : 'ok';
}

// ---------- data: one shared poll for the gauge and the panel ----------
// last known numbers, kept in the browser: the gauge shows them at once on load and keeps them
// while a fresh report is still being read (no "—", no jumping)
const CACHE_KEY = 'ug-usage-cache';
function cached(){ try { return JSON.parse(localStorage.getItem(CACHE_KEY) || 'null'); } catch (e) { return null; } }
const hasLive = a => !!(a && (a.windows || []).some(w => !w.expired));
// keep what we knew for an account whose new answer has no live windows yet (report still loading)
function keepKnown(prev, next){
  if (!prev) return next;
  const fill = (old, cur) => (!hasLive(cur) && hasLive(old) ? { ...old, ...cur, windows: old.windows, updated: old.updated, stale: true } : cur);
  const out = fill(prev, next);
  const before = new Map((prev.accounts || []).map(a => [a.id, a]));
  if (next.accounts) out.accounts = next.accounts.map(a => fill(before.get(a.id), a));
  return out;
}
Store.define('usage', cached());
Store.define('acct', 'main');          // the account the open session uses (set by the composer's account chip)
let busy = false, panelOpen = false;
async function load(){
  if (busy) return; busy = true;
  const ctl = new AbortController(), to = setTimeout(() => ctl.abort(), 8000);
  try { const r = await fetch('/usage' + (panelOpen ? '?open=1' : ''), { cache: 'no-store', signal: ctl.signal }); if (r.ok){
    const u = keepKnown(Store.get('usage'), await r.json());
    Store.set('usage', u);
    try { localStorage.setItem(CACHE_KEY, JSON.stringify(u)); } catch (e) {}
  } }
  catch (e) {} finally { clearTimeout(to); busy = false; }
}
// the panel's refresh button: ask every account for fresh numbers now, then follow until they are in
Store.define('usageRefreshing', false);
const anyRefreshing = u => !!(u && (u.refreshing || (u.accounts || []).some(a => a.refreshing)));
async function refreshNow(){
  if (Store.get('usageRefreshing')) return;
  Store.set('usageRefreshing', true);
  try {
    const r = await fetch('/usage?refresh=1&open=1', { cache: 'no-store' });
    if (r.ok) Store.set('usage', keepKnown(Store.get('usage'), await r.json()));
    for (let i = 0; i < 25 && anyRefreshing(Store.get('usage')); i++){   // up to ~50 s
      await new Promise(res => setTimeout(res, 2000));
      busy = false; await load();
    }
  } catch (e) {}
  Store.set('usageRefreshing', false);
}
const REFRESH = '<path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/>';

load(); setInterval(() => { if (document.visibilityState === 'visible' && !panelOpen) load(); }, POLL);
document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') load(); });

// ---------- formatting (digits follow the UI language) ----------
const loc = () => (lang === 'fa' ? 'fa-IR' : lang === 'ar' ? 'ar' : 'en-GB');
const pct = n => new Intl.NumberFormat(loc(), { maximumFractionDigits: 0 }).format(Math.round(n)) + (lang === 'en' ? '%' : '٪');
const num = n => new Intl.NumberFormat(loc()).format(n);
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
  if (s < 5400) return num(Math.round(s / 60)) + ' ' + t('min ago');
  if (s < 172800) return num(Math.round(s / 3600)) + ' ' + t('h ago');
  return num(Math.round(s / 86400)) + ' ' + t('days ago');
}
function money(v, decimals, cur){
  if (typeof v !== 'number') return '';
  return new Intl.NumberFormat(loc(), { style: 'currency', currency: cur || 'USD' }).format(v / Math.pow(10, decimals || 0));
}
// at the current rate, when would this window run out? (only when that is before the reset)
function runsOut(w){
  if (!w.resets_at || !(w.elapsed > 15) || !(w.used > 0) || w.used >= 100) return 0;
  const start = w.resets_at - w.window, spent = Date.now() / 1000 - start;
  const at = start + spent * 100 / w.used;
  return at < w.resets_at ? at : 0;
}
const live = u => (u && u.windows || []).filter(w => !w.expired);
// the fullest window (fallback when there is no session number)
const tightest = u => live(u).reduce((a, w) => (!a || w.used > a.used ? w : a), null);
// what the gauge and the account headers show: the 5-hour session; the weekly only when no session number
const shown = u => live(u).find(w => w.key === 'five_hour') || tightest(u);
const short = w => w.key === 'five_hour' ? t('5h') : w.key === 'seven_day' ? t('7d') : w.label;
const title = w => w.key === 'five_hour' ? t('Session usage') : t(w.label);

// ---------- one bar: fill = used, white marker = where an even pace would be now ----------
function Bar({ w }){
  return html`<span class=${'ug-bar ' + tone(w)} aria-hidden="true">
    <i class="ug-fill" style=${'width:' + Math.min(100, w.used) + '%'}></i>
    ${w.elapsed !== undefined && html`<i class="ug-pace" style=${'inset-inline-start:' + w.elapsed + '%'}></i>`}
  </span>`;
}

function Row({ w, note }){
  const out = runsOut(w), a = w.ahead;
  const pace = a === undefined ? '' : Math.abs(a) < 3 ? t('On pace')
    : a > 0 ? pct(a) + ' ' + t('ahead of pace — using it faster than it refills') : pct(-a) + ' ' + t('under pace — you have room');
  return html`<div class="ug-row">
    <div class="ug-top"><span class="ug-name"><b>${title(w)}</b>
      ${w.key === 'five_hour' ? html`<small>${t('5-hour rolling window')}</small>` : html`<span class="ug-tag">${t('Weekly')}</span>`}</span>
      <span class=${'ug-pct ' + tone(w)}>${pct(w.used)} <small>${t('used')}</small></span></div>
    <${Bar} w=${w}/>
    <div class="ug-meta">
      ${w.resets_at && html`<span>${t('Resets')} ${when(w.resets_at)}</span>`}
      ${pace && html`<span class=${'ug-pacetxt ' + (a >= 3 ? 'ahead' : '')}>${pace}</span>`}
      ${out > 0 && html`<span class="ug-out">${t('At this pace it runs out')} ${when(out)}</span>`}
      ${note && html`<span class="ug-note">${note}</span>`}
    </div>
  </div>`;
}

function Breakdown({ rows }){
  if (!rows || !rows.length) return null;
  return html`<div class="ug-row ug-brk">
    <div class="ug-top"><span class="ug-name"><b>${t('This week by app')}</b><small>${t('Share of your weekly usage')}</small></span></div>
    ${rows.map(r => html`<div class="ug-brow"><span class="ug-blbl">${t(r.label)}</span>
      <span class="ug-bar thin" aria-hidden="true"><i class="ug-fill" style=${'width:' + Math.min(100, r.share || 0) + '%'}></i></span>
      <span class="ug-bval">${pct(r.share || 0)}</span></div>`)}
  </div>`;
}

function Extra({ e }){
  if (!e) return null;
  const used = money(e.used, e.decimals, e.currency), lim = money(e.limit, e.decimals, e.currency);
  const why = e.reason === 'out_of_credits' ? t('out of credits') : e.reason ? e.reason.replace(/_/g, ' ') : '';
  return html`<div class="ug-extra"><b>${t('Extra usage')}</b>
    <span>${e.enabled ? t('on') : t('off')}${!e.enabled && why ? ' · ' + why : ''}${lim ? ' · ' + used + ' / ' + lim : ''}</span></div>`;
}

// another account (profile): its own plan limits, compact
function Account({ a, color }){
  const ws = live(a), w = shown(a);
  const [open, setOpen] = useState(() => openSet().has(a.id));
  const toggle = () => {
    const s = openSet(); open ? s.delete(a.id) : s.add(a.id);
    try { localStorage.setItem(OPEN_KEY, JSON.stringify([...s])); } catch (e) {}
    setOpen(!open);
  };
  const why = a.report_error ? (/log ?in|auth|credential|401/i.test(a.report_error) ? t('Not signed in') : a.report_error) : '';
  return html`<div class="ug-acct" style=${'--acct:' + color}>
    <button class="ug-ahead" aria-expanded=${String(open)} onClick=${toggle}>
      <${Icon} d=${FUEL} size=${13}/><b>${a.name || a.id}</b>
      ${a.plan && html`<span class="ug-plan">${a.plan.charAt(0).toUpperCase() + a.plan.slice(1)}</span>`}
      ${w && html`<span class="ug-asum">${short(w)} <b>${pct(w.used)}</b> ${t('used')}</span>`}
      <svg class="ug-chev" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="m6 9 6 6 6-6"/></svg>
    </button>
    ${open && (ws.length ? ws.map(w => html`<${Row} w=${w}/>`)
      : html`<p class="ug-empty">${why || (a.loading ? t('Loading…') : t('No usage yet for this account.'))}</p>`)}
    ${open && a.updated > 0 && html`<span class="ug-upd ug-aupd">${t('Updated')} ${ago(a.updated)}</span>`}
  </div>`;
}

function Panel({ u: all }){
  const { cur: u, curName, others } = split(all, Store.get('acct'));
  const box = useRef(null);
  useEffect(() => {
    // keep it inside the window by moving its left edge (layout, so the browser snaps it to whole
    // pixels); a fractional transform made the text blurry once the panel became scrollable
    const m = box.current; if (!m) return;
    const place = () => {
      m.style.left = m.style.right = '';
      if (getComputedStyle(m).position === 'fixed') return;   // phones: the panel spans the screen (CSS)
      const wrap = m.offsetParent || m.parentElement, r = m.getBoundingClientRect(), pad = 8;
      const want = Math.round(Math.max(pad, Math.min(r.left, innerWidth - pad - r.width)));
      if (Math.abs(want - r.left) > 0.01){
        m.style.right = 'auto';
        m.style.left = (want - wrap.getBoundingClientRect().left) + 'px';   // lands on the whole pixel `want`
      }
    };
    place();
    addEventListener('resize', place);
    return () => removeEventListener('resize', place);
  }, []);
  const ws = live(u), models = ws.filter(w => w.key.startsWith('model:'));
  const noModels = u && u.models_known && u.models === 0 ? t('Your plan has no separate per-model weekly limits.') : '';
  return html`<div class="ug-pop" ref=${box} role="dialog" aria-label=${t('Plan usage')} dir=${lang === 'en' ? 'ltr' : 'rtl'} onClick=${e => e.stopPropagation()}>
    <div class="ug-head"><b>${t('Plan usage')}</b>${others.length ? html`<span class="ug-tag">${curName || t('Main')}</span>` : null}${u && u.plan && html`<span class="ug-plan">${u.plan.charAt(0).toUpperCase() + u.plan.slice(1)}</span>`}
      ${u && u.updated > 0 && html`<span class="ug-upd">${t('Updated')} ${ago(u.updated)}</span>`}
      <button class=${'ug-refresh' + (Store.get('usageRefreshing') ? ' spin' : '')} onClick=${refreshNow} disabled=${Store.get('usageRefreshing')}
        aria-label=${t('Refresh usage')} data-tip=${t('Refresh usage')}><${Icon} d=${REFRESH} size=${14}/></button></div>
    ${ws.length ? html`
      ${ws.filter(w => !w.key.startsWith('model:')).map(w => html`<${Row} w=${w} note=${w.key === 'seven_day' && !models.length ? noModels : ''}/>`)}
      ${models.map(w => html`<${Row} w=${w}/>`)}
      <${Breakdown} rows=${u.breakdown}/>
      <${Extra} e=${u.extra}/>
      ${others.length ? html`<div class="ug-sec">${t('Other accounts')}</div>
        ${others.map(a => html`<${Account} a=${a} color=${a.color}/>`)}` : null}`
      : html`<p class="ug-empty">${u && u.statusline === 'off' && !u.plan
        ? t('Not set up yet. Run install.sh again: it adds Claude Code’s status line, which passes the usage here.')
        : t('No usage yet. It shows after Claude’s next reply in a Claude.ai plan session (Pro / Max).')}</p>`}
    <div class="ug-foot">
      <span class="ug-key"><span class="ug-bar demo" aria-hidden="true"><i class="ug-fill" style="width:62%"></i><i class="ug-pace" style="inset-inline-start:45%"></i></span>
        ${t('White line = even pace (where you’d be if you spread usage over the whole window). Bar past the line: you’re using it faster than it refills.')}</span>
      <span>${t('From Claude Code (status line and usage report).')}</span>
    </div>
  </div>`;
}

export function UsageGauge(){
  useStore(['usage', 'lang', 'acct', 'pinGauge', 'usageRefreshing']);
  const [open, setOpen] = useState(false);
  const ref = useRef(null);
  useEffect(() => {
    panelOpen = open;
    if (!open) return;
    load(); const again = setTimeout(load, 3500), id = setInterval(load, POLL_OPEN);   // the report takes a few seconds
    const off = e => { if (ref.current && !ref.current.contains(e.target)) setOpen(false); };
    const esc = e => { if (e.key === 'Escape') setOpen(false); };
    document.addEventListener('click', off); document.addEventListener('keydown', esc);
    return () => { clearTimeout(again); clearInterval(id); document.removeEventListener('click', off); document.removeEventListener('keydown', esc); };
  }, [open]);
  // keep --hdr-h = the top bar's height, so a pinned gauge (setting) can stay on screen while the bar hides
  useEffect(() => {
    const hdr = ref.current && ref.current.closest('header'); if (!hdr || !window.ResizeObserver) return;
    const ro = new ResizeObserver(() => hdr.style.setProperty('--hdr-h', hdr.offsetHeight + 'px')); ro.observe(hdr);
    return () => ro.disconnect();
  }, []);
  const { cur: u, curName } = split(Store.get('usage'), Store.get('acct')), w = shown(u);
  const used = w ? Math.min(100, w.used) : null, fast = w && w.ahead >= 3;
  const tip = w
    ? (curName ? curName + ' — ' : '') + title(w) + ': ' + pct(used) + ' ' + t('used') + (fast ? ' · ' + t('ahead of pace') : '')
      + ' — ' + t('click for details')
    : t('Plan usage');
  const acctCol = curName ? (split(Store.get('usage'), Store.get('acct')).cur || {}).color || acctColor(0) : '';
  return html`<div class=${'ug-wrap' + (Store.get('pinGauge') ? ' pinned' : '')} ref=${ref} style=${acctCol ? '--acct:' + acctCol : ''}>
    <button class=${'ug-btn tip-r' + (acctCol ? ' is-acct' : '') + (open ? ' tipoff' : '') + ' ' + tone(w) + (fast ? ' fast' : '')}
      aria-expanded=${String(open)} aria-haspopup="dialog" data-tip=${tip} aria-label=${tip}
      onClick=${e => { e.stopPropagation(); setOpen(o => !o); }}>
      <${Icon} d=${FUEL} size=${15}/>
      ${curName && html`<span class="ug-acc">${curName}</span>`}
      ${w && html`<span class="ug-win">${short(w)}</span>`}
      <span class="ug-tank" aria-hidden="true">
        <i class="ug-fill" style=${'width:' + (used === null ? 0 : used) + '%'}></i>
        ${w && w.elapsed !== undefined && html`<i class="ug-pace" style=${'inset-inline-start:' + w.elapsed + '%'}></i>`}
      </span>
      <span class="ug-num">${used === null ? '—' : html`<b>${pct(used)}</b> <small>${t('used')}</small>`}</span>
    </button>
    ${open && html`<${Panel} u=${Store.get('usage')}/>`}
  </div>`;
}
