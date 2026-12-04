// claude-perfect-ui · bottom UI: lock + Latest dock, "Claude is working" row, prompt box (Preact)
import { html, useStore, useState, useEffect, useRef, useLayoutEffect, t, Icon } from './lib.js';

const LOCK_ON = '<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>';
const LOCK_OFF = '<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 7.5-2"/>';
const ARROW_DOWN = '<path d="M12 5v14M19 12l-7 7-7-7"/>';
const ARROW_UP = '<path d="M12 19V5M5 12l7-7 7 7"/>';

// ---------- dock: auto-scroll lock + jump to latest ----------
export function Dock(){
  useStore(['autoScroll', 'atEnd', 'newCnt', 'lang']);
  const tip = autoScroll ? 'Auto-scroll is on — click to pause' : 'Auto-scroll paused — click to follow the newest message';
  return html`<div class=${'dock' + (atEnd && autoScroll ? ' hide' : '')} role="toolbar" aria-label=${t('Scroll controls')}>
    <button class="dk-lock tip-up" aria-pressed=${String(autoScroll)} data-tip=${t(tip)} aria-label=${t(tip)}
      onClick=${() => { autoScroll = !autoScroll; }}><${Icon} d=${autoScroll ? LOCK_ON : LOCK_OFF} size=${17} sw=${2.2}/></button>
    <button class="dk-fly tip-up" data-tip=${t('Jump to the newest message (G)')} onClick=${goLatest}>
      <${Icon} d=${ARROW_DOWN} size=${16} sw=${2.4}/><span>${t('Latest')}</span>
      ${newCnt > 0 && html`<span class="dk-new show" aria-live="polite">${t((newCnt > 99 ? '99+' : newCnt) + ' new')}</span>`}
    </button>
  </div>`;
}

// ---------- "Claude is working" row under the last message ----------
const PHASE = { thinking: 'Thinking…', writing: 'Writing…', compacting: 'Compacting conversation…' };
// one icon per phase, so the row says what Claude is doing at a glance
const WK_ICON = {
  thinking: '<path d="M12 3l1.9 5.8L20 11l-6.1 2.2L12 19l-1.9-5.8L4 11l6.1-2.2z"/>',             // Claude spark
  writing: '<path d="M17 3a2.85 2.85 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5Z"/>',                       // pen
  compacting: '<path d="m12 2 9 5-9 5-9-5 9-5Z"/><path d="m3 12 9 5 9-5"/><path d="m3 17 9 5 9-5"/>' // layers
};
const elapsed = s => fmtDur(Math.max(0, Math.floor(s)) * 1000);   // units follow the UI language
// "Run in background" for a long shell command: a terminal session gets Ctrl+B;
// a background run can only stop the command (Claude goes on with the turn).
function BgBtn({ sid, psince }){
  const [busy, setBusy] = useState(false);
  useEffect(() => { setBusy(false); }, [psince]);   // a new command: the button is fresh again
  const go = async () => {
    if (busy) return;
    setBusy(true);
    const say = m => window.TabActions && TabActions.toast(m);
    let ok = false;
    try {
      const tk = (await (await fetch('/token', { cache: 'no-store' })).json()).token || '';
      const r = await fetch('/prompt', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Viewer-Token': tk }, body: JSON.stringify({ sid, bgtool: 1 }) });
      const j = await r.json().catch(() => ({}));
      ok = !!j.ok;
      say(ok ? (j.how === 'background' ? t('Command moved to the background') : t('Command stopped — Claude goes on'))
             : t('Could not move the command') + (j.error ? ': ' + t(j.error) : ''));
    } catch (e) { say(t('Could not reach the viewer server.')); }
    if (!ok) setBusy(false);   // on success stay "working…" until the row moves on
  };
  return html`<button class=${'wk-bg' + (busy ? ' on' : '')} disabled=${busy} aria-busy=${String(busy)}
    data-tip=${t('Stop waiting for this command')} onClick=${go}>
    ${busy ? html`<span class="wk-spin" aria-hidden="true"></span>${t('Moving…')}` : t('Run in background')}</button>`;
}
export function Working(){
  useStore(['sessions', 'current', 'view', 'lang']);
  const [, tick] = useState(0);
  useEffect(() => { const i = setInterval(() => tick(n => n + 1), 1000); return () => clearInterval(i); }, []);
  // main conversation: the session's own state; a subagent: that agent's row (running = still writing its file)
  const aid = view && view.startsWith(current + '.agent-') ? view.slice(current.length + 7) : '';
  const a = aid && (agents[current] || []).find(r => r.aid === aid);
  const s = aid ? (a && a.running ? { busy: true, phase: a.phase, since: a.since, psince: a.psince } : null) : sessions.find(x => x.sid === current);
  if (!(s && s.busy && (aid || view === current) && cache[view] && cache[view].raw !== null)) return null;
  const ph = s.phase || 'thinking', tool = ph.startsWith('tool:') ? ph.slice(5) : '';
  const kind = tool ? 'tool' : (WK_ICON[ph] ? ph : 'thinking');
  return html`<div class=${'working wk-' + kind} dir=${lang === 'en' ? 'ltr' : 'rtl'} role="status" aria-live="polite">
    <span class="wk-ic" aria-hidden="true">${tool ? html`<span class="wk-ring"></span>` : html`<${Icon} d=${WK_ICON[kind]} size=${15} sw=${2}/>`}</span>
    <span class="wk-lbl">${tool ? html`${t('Running')} <bdi class="wk-tool">${tool}</bdi>…` : t(PHASE[ph] || 'Thinking…')}</span>
    ${tool && s.psince ? html`<span class="wk-time" data-tip=${t('How long this command has been running') + (s.since ? ' · ' + t('total') + ' ' + elapsed(Date.now() / 1000 - s.since) : '')}>${elapsed(Date.now() / 1000 - s.psince)}</span>` : null}
    ${tool === 'Bash' && !aid ? html`<${BgBtn} sid=${current} psince=${s.psince}/>` : null}
    ${s.since && !(tool && s.psince) ? html`<span class="wk-time" data-tip=${t('Since your message')}>${elapsed(Date.now() / 1000 - s.since)}</span>` : null}
    <span class="wk-bar" aria-hidden="true"></span>
  </div>`;
}
// prompt box lives in ./composer.js
