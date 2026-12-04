// claude-perfect-ui · live browser panel. The viewer runs its own headless Chrome on port 9222
// (internal/app/browser.go); Claude's chrome-devtools MCP drives the same Chrome. This panel talks
// to Chrome's DevTools websocket directly: a live picture (Page.startScreencast), and — after
// "Take control" — your clicks, scrolls and keys. It opens by itself when Claude uses a browser tool.
import { html, useStore, useState, useEffect, useRef, t, Icon } from './lib.js';

const I = {
  globe: '<circle cx="12" cy="12" r="10"/><path d="M2 12h20M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z"/>',
  x: '<path d="M18 6 6 18M6 6l12 12"/>',
  back: '<path d="m15 18-6-6 6-6"/>',
  fwd: '<path d="m9 18 6-6-6-6"/>',
  reload: '<path d="M21 12a9 9 0 1 1-3-6.7L21 8"/><path d="M21 3v5h-5"/>',
  hand: '<path d="M18 11V6a2 2 0 0 0-4 0v5M14 10V4a2 2 0 0 0-4 0v6M10 10.5V6a2 2 0 0 0-4 0v8"/><path d="M18 8a2 2 0 1 1 4 0v6a8 8 0 0 1-8 8h-2c-2.8 0-4.5-.86-5.99-2.34l-3.6-3.6a2 2 0 0 1 2.83-2.82L7 15"/>',
  play: '<path d="m5 3 14 9-14 9V3z"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
};
// empty tab: show an empty address bar (with its placeholder), not "about:blank"
const blankUrl = u => !u || /^(about:blank|chrome:\/\/newtab)/.test(u) ? '' : u;
const W_KEY = 'faview-bp-w', OPEN_KEY = 'faview-bp';
const store = (k, v) => { try { v == null ? localStorage.removeItem(k) : localStorage.setItem(k, v); } catch (e) {} };
const read = k => { try { return localStorage.getItem(k); } catch (e) { return null; } };

let token = null;
const getToken = async () => { if (!token){ try { token = (await (await fetch('/token', { cache: 'no-store' })).json()).token; } catch (e) {} } return token; };
const post = async (path, body) => {
  const r = await fetch(path, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Viewer-Token': (await getToken()) || '' }, body: JSON.stringify(body) });
  return r.json().catch(() => ({}));
};

// keys Chrome needs as key events (everything else is typed as text)
const KEYS = { Enter: 13, Backspace: 8, Tab: 9, Escape: 27, ArrowLeft: 37, ArrowUp: 38, ArrowRight: 39, ArrowDown: 40,
  Delete: 46, Home: 36, End: 35, PageUp: 33, PageDown: 34 };

// "click · Pay now" — short caption of what Claude is doing in the browser
const TOOL_LABEL = { navigate_page: 'Opening', new_page: 'Opening a tab', click: 'Clicking', fill: 'Typing', fill_form: 'Filling a form',
  type_text: 'Typing', press_key: 'Pressing a key', hover: 'Hovering', take_screenshot: 'Taking a screenshot', take_snapshot: 'Reading the page',
  evaluate_script: 'Running a script', wait_for: 'Waiting', browser_navigate: 'Opening', browser_click: 'Clicking', browser_type: 'Typing',
  browser_snapshot: 'Reading the page', browser_take_screenshot: 'Taking a screenshot', browser_press_key: 'Pressing a key', browser_wait_for: 'Waiting' };
const caption = a => {
  if (!a || !a.tool) return '';
  const lbl = TOOL_LABEL[a.tool] || a.tool.replace(/^browser_/, '').replace(/_/g, ' ');
  const i = a.input || {}, what = i.element || i.text || i.value || i.url || i.key || '';
  return t(lbl) + (what ? ' · ' + what : '');
};

// Is this page itself open inside a robot-driven browser (Claude testing the viewer)?
// Then no browser panel here, or the panel shows its own tab inside itself, again and
// again (a mirror). Check: robot flag, or one of the panel Chrome's tabs has our title.
const robotCheck = (async () => {
  if (navigator.webdriver === true) return true;
  const old = document.title, mark = 'cpui-self-' + Math.random().toString(36).slice(2);
  document.title = mark;
  let hit = false;
  try { const j = await (await fetch('/browser', { cache: 'no-store' })).json(); hit = ((j && j.tabs) || []).some(x => x.title === mark); } catch (e) {}
  if (document.title === mark) document.title = old;
  return hit;
})();

export function BrowserPanel(){
  const [robot, setRobot] = useState(null);   // null = still checking
  useEffect(() => { robotCheck.then(setRobot); }, []);
  return robot === false ? html`<${Panel}/>` : null;
}

function Panel(){
  useStore(['current', 'sessions', 'lang']);
  const [open, setOpen] = useState(read(OPEN_KEY) === '1');
  const [st, setSt] = useState(null);           // GET /browser
  const [tab, setTab] = useState('');           // DevTools target id shown
  const [conn, setConn] = useState('');         // '', 'ok', 'err'
  const [url, setUrl] = useState('');
  const [editUrl, setEditUrl] = useState(null);
  const [act, setAct] = useState(null);         // newest browser tool call in this session
  const [ctl, setCtl] = useState(false);        // you control the page
  const [starting, setStarting] = useState(false);
  const [hasFrame, setHasFrame] = useState(false);
  const ws = useRef(null), meta = useRef(null), img = useRef(null), mid = useRef(1), known = useRef(null), seenAct = useRef({}), lastMove = useRef(0), closedAt = useRef(0);

  // page layout: body.bp-open moves the chat left by the panel width
  useEffect(() => {
    document.body.classList.toggle('bp-open', open); store(OPEN_KEY, open ? '1' : null);
    const w = Math.max(320, Math.min(+read(W_KEY) || Math.round(innerWidth * 0.42), innerWidth - 360));
    document.documentElement.style.setProperty('--bp-open-w', w + 'px');
  }, [open]);
  useEffect(() => { const f = () => setOpen(o => !o); addEventListener('bp-toggle', f); return () => removeEventListener('bp-toggle', f); }, []);

  // Chrome status + tabs (only while open)
  const loadSt = async () => { try { const j = await (await fetch('/browser', { cache: 'no-store' })).json(); setSt(j); return j; } catch (e) { return null; } };
  useEffect(() => { if (!open) return; loadSt(); const id = setInterval(loadSt, 2500); return () => clearInterval(id); }, [open]);
  // follow tabs: keep the shown one; a tab that just appeared (Claude opened it) takes over
  useEffect(() => {
    const tabs = (st && st.tabs) || [];
    const ids = tabs.map(x => x.id), fresh = known.current ? ids.filter(i => !known.current.includes(i)) : [];
    known.current = ids;
    if (fresh.length) setTab(fresh[0]);
    else if (!ids.includes(tab)) setTab(ids[0] || '');
  }, [st]);

  // what Claude is doing: poll the transcript; a new browser call opens the panel
  useEffect(() => {
    if (!current) return; let live = true;
    const tick = async () => {
      try {
        const a = await (await fetch('/browser/activity?sid=' + encodeURIComponent(current), { cache: 'no-store' })).json();
        if (!live) return; setAct(a && a.tool ? a : null);
        if (a && a.id && seenAct.current[current] !== a.id){
          const first = seenAct.current[current] === undefined; seenAct.current[current] = a.id;
          const recent = a.ts && Date.now() - Date.parse(a.ts) < 90e3;
          if (recent && (!first || !a.done)) setOpen(true);   // every new browser call opens it, even after you closed it
        }
      } catch (e) {}
    };
    tick(); const id = setInterval(tick, 1000); return () => { live = false; clearInterval(id); };
  }, [current]);

  // live picture: DevTools websocket of the shown tab
  const send = (method, params) => { const s = ws.current; if (s && s.readyState === 1) s.send(JSON.stringify({ id: mid.current++, method, params: params || {} })); };
  useEffect(() => {
    const target = open && st && (st.tabs || []).find(x => x.id === tab);
    if (!target || !target.ws) return;
    setConn(''); setHasFrame(false); setUrl(blankUrl(target.url));
    let s; try { s = new WebSocket(target.ws); } catch (e) { setConn('err'); return; }
    ws.current = s;
    s.onopen = () => {
      setConn('ok');
      send('Page.enable'); send('Page.bringToFront');
      send('Page.startScreencast', { format: 'jpeg', quality: 70, maxWidth: 1600, maxHeight: 1600, everyNthFrame: 1 });
    };
    s.onmessage = ev => {
      let m; try { m = JSON.parse(ev.data); } catch (e) { return; }
      if (m.method === 'Page.screencastFrame'){
        const p = m.params; meta.current = p.metadata;
        if (img.current) img.current.src = 'data:image/jpeg;base64,' + p.data;
        setHasFrame(true); send('Page.screencastFrameAck', { sessionId: p.sessionId });
      } else if (m.method === 'Page.frameNavigated' && m.params.frame && !m.params.frame.parentId) setUrl(blankUrl(m.params.frame.url));
    };
    s.onerror = () => setConn(c => c === 'ok' ? c : 'err');
    return () => { try { s.close(); } catch (e) {} if (ws.current === s) ws.current = null; };
  }, [open, tab, st && st.running, ((st && st.tabs) || []).find(x => x.id === tab)?.ws]);

  async function start(){ setStarting(true); const j = await post('/browser', { start: 1 }).catch(() => ({})); setStarting(false); if (j.running) setSt(j); else loadSt(); }
  async function newTab(){ const j = await post('/browser', { newtab: 'about:blank' }).catch(() => ({})); if (j.running) setSt(j); }
  async function closeTab(id){
    const tabs = (st && st.tabs) || [], i = tabs.findIndex(x => x.id === id);
    if (id === tab){ const next = tabs[i + 1] || tabs[i - 1]; setTab(next ? next.id : ''); }
    const j = await post('/browser', { close: id }).catch(() => ({}));
    if (j.running) setSt(j); else loadSt();
  }
  function go(u){
    u = (u || '').trim(); if (!u) return;
    if (!/^[a-z]+:/i.test(u)) u = /\s/.test(u) || !/\./.test(u) ? 'https://www.google.com/search?q=' + encodeURIComponent(u) : 'https://' + u;
    send('Page.navigate', { url: u }); setEditUrl(null);
  }
  async function handBack(){
    setCtl(false);
    if (!current) return;
    const j = await post('/prompt', { sid: current, text: 'I finished what I needed to do in the browser. Please continue.' }).catch(() => ({}));
    if (typeof TabActions !== 'undefined') TabActions.toast(j.ok ? t('Sent ✓ — Claude continues') : t('Could not send'));
  }

  // your input (only in control mode): map panel pixels to page pixels
  const pt = e => {
    const r = img.current.getBoundingClientRect(), m = meta.current || {};
    return { x: Math.round((e.clientX - r.left) / r.width * (m.deviceWidth || r.width)), y: Math.round((e.clientY - r.top) / r.height * (m.deviceHeight || r.height)) };
  };
  const mouse = (type, e, extra) => { if (!ctl || !meta.current) return; const p = pt(e);
    send('Input.dispatchMouseEvent', { type, x: p.x, y: p.y, button: type === 'mouseMoved' ? 'none' : 'left', buttons: e.buttons, clickCount: type === 'mouseMoved' ? 0 : 1, ...extra }); };
  const onKey = e => {
    if (!ctl) return; e.preventDefault(); e.stopPropagation();
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'v') return;          // paste event types it
    if (e.key.length === 1 && !e.metaKey && !e.ctrlKey){ send('Input.insertText', { text: e.key }); return; }
    const code = KEYS[e.key]; if (!code) return;
    const base = { key: e.key, code: e.code, windowsVirtualKeyCode: code, nativeVirtualKeyCode: code };
    send('Input.dispatchKeyEvent', { type: e.key === 'Enter' ? 'keyDown' : 'rawKeyDown', ...base, ...(e.key === 'Enter' ? { text: '\r', unmodifiedText: '\r' } : {}) });
    send('Input.dispatchKeyEvent', { type: 'keyUp', ...base });
  };

  if (!open) return null;
  const tabs = (st && st.tabs) || [];
  const busy = act && !act.done;
  return html`<aside class=${'bp' + (ctl ? ' bp-ctl' : '')} aria-label=${t('Browser')} dir="ltr">
    <div class="bp-grip" title=${t('Drag to resize')} onMouseDown=${e => {
      e.preventDefault(); const move = ev => { const w = Math.max(320, Math.min(innerWidth - ev.clientX, innerWidth - 360));
        document.documentElement.style.setProperty('--bp-open-w', w + 'px'); store(W_KEY, w); };
      const up = () => { removeEventListener('mousemove', move); removeEventListener('mouseup', up); document.body.classList.remove('bp-drag'); };
      document.body.classList.add('bp-drag'); addEventListener('mousemove', move); addEventListener('mouseup', up); }}></div>
    <div class="bp-bar">
      <button class="bp-b" aria-label=${t('Back')} onClick=${() => send('Runtime.evaluate', { expression: 'history.back()' })}><${Icon} d=${I.back} size=${15}/></button>
      <button class="bp-b" aria-label=${t('Forward')} onClick=${() => send('Runtime.evaluate', { expression: 'history.forward()' })}><${Icon} d=${I.fwd} size=${15}/></button>
      <button class="bp-b" aria-label=${t('Reload')} onClick=${() => send('Page.reload')}><${Icon} d=${I.reload} size=${14}/></button>
      <input class="bp-url" spellcheck="false" value=${editUrl ?? url} placeholder=${t('Type a web address')}
        onFocus=${e => { setEditUrl(url); requestAnimationFrame(() => e.target.select()); }} onBlur=${() => setEditUrl(null)}
        onInput=${e => setEditUrl(e.target.value)} onKeyDown=${e => { e.stopPropagation(); if (e.key === 'Enter') go(e.target.value); if (e.key === 'Escape') e.target.blur(); }}/>
      <button class="bp-b" aria-label=${t('Close')} data-tip=${t('Close the browser panel')} onClick=${() => { closedAt.current = Date.now(); setOpen(false); }}><${Icon} d=${I.x} size=${15}/></button>
    </div>
    ${st && st.running && html`<div class="bp-tabs" role="tablist" aria-label=${t('Tabs')}>
      ${tabs.map(x => { const name = blankUrl(x.url) ? (x.title || x.url) : t('New tab');
        return html`<div key=${x.id} class=${'bp-tab' + (x.id === tab ? ' on' : '')} role="tab" aria-selected=${x.id === tab} title=${name}
          onClick=${() => setTab(x.id)} onAuxClick=${e => { if (e.button === 1){ e.preventDefault(); closeTab(x.id); } }}>
          <span class="bp-tab-t">${name}</span>
          <button class="bp-tab-x" aria-label=${t('Close tab')} title=${t('Close tab')} onClick=${e => { e.stopPropagation(); closeTab(x.id); }}><${Icon} d=${I.x} size=${11}/></button>
        </div>`; })}
      <button class="bp-b bp-tab-new" aria-label=${t('New tab')} data-tip=${t('New tab')} onClick=${newTab}><${Icon} d=${I.plus} size=${14}/></button>
    </div>`}
    <div class="bp-view">
      ${!st ? html`<div class="bp-msg">${t('Loading…')}</div>`
      : !st.running ? html`<div class="bp-msg"><${Icon} d=${I.globe} size=${32} sw=${1.5}/>
          <p>${st.chrome === false ? t('Google Chrome is not installed.') : t('The browser is not running.')}</p>
          ${st.chrome !== false && html`<button class="bp-start" disabled=${starting} onClick=${start}>${starting ? t('Starting…') : t('Start browser')}</button>`}
          <small>${t('Claude uses this browser through its chrome-devtools tools. You see it here live.')}</small></div>`
      : conn === 'err' ? html`<div class="bp-msg"><p>${t('Another Chrome is using port 9222, and it does not allow this page to connect.')}</p>
          <small>${t('Quit that Chrome, then reopen this panel: the viewer starts its own.')}</small></div>`
      : !tabs.length ? html`<div class="bp-msg"><p>${t('No open tabs.')}</p><button class="bp-start" onClick=${newTab}>${t('New tab')}</button></div>`
      : null}
      <div class=${'bp-screen' + (hasFrame && st && st.running && conn !== 'err' ? '' : ' hide')} tabIndex="0"
        onMouseDown=${e => { e.currentTarget.focus(); mouse('mousePressed', e); }} onMouseUp=${e => mouse('mouseReleased', e)}
        onMouseMove=${e => { const n = Date.now(); if (n - lastMove.current > 50){ lastMove.current = n; mouse('mouseMoved', e); } }}
        onWheel=${e => { if (!ctl || !meta.current) return; e.preventDefault(); const p = pt(e); send('Input.dispatchMouseEvent', { type: 'mouseWheel', x: p.x, y: p.y, deltaX: e.deltaX, deltaY: e.deltaY }); }}
        onKeyDown=${onKey} onPaste=${e => { if (!ctl) return; e.preventDefault(); send('Input.insertText', { text: e.clipboardData.getData('text') }); }}>
        <img ref=${img} alt=${t('Live browser view')} draggable="false"/>
        ${busy && html`<div class="bp-cap"><span class="bp-dot"></span><bdi dir="auto">${caption(act)}</bdi></div>`}
      </div>
    </div>
    <div class="bp-foot">
      ${ctl
        ? html`<span class="bp-you">${t('You are in control — Claude should wait')}</span>
            <button class="bp-give" onClick=${handBack}><${Icon} d=${I.play} size=${13}/>${t('Give back to Claude')}</button>
            <button class="bp-b2" onClick=${() => setCtl(false)}>${t('Stop')}</button>`
        : html`<span class="bp-st">${busy ? t('Claude is using the browser') : act ? t('Claude used the browser') + ' · ' + caption(act) : t('Watching')}</span>
            <button class="bp-take" disabled=${!hasFrame} onClick=${() => setCtl(true)} data-tip=${t('Click and type in the page yourself (log in, solve a captcha…)')}>
              <${Icon} d=${I.hand} size=${14}/>${t('Take control')}</button>`}
    </div>
  </aside>`;
}
