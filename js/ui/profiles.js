// claude-perfect-ui · Claude accounts (profiles). Server: internal/app/profiles*.go
//   ProfilesSection — Settings: list, log in / out, add, import old folders, rename, remove
//   ProfileChip     — composer: which account sends this session's next message
//   RunErrorStrip   — composer: "not logged in" / "hit its limit" after a background run failed
import { html, useStore, useState, useEffect, useRef, t, Icon } from './lib.js';

const I = {
  user: '<path d="M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2"/><circle cx="12" cy="7" r="4"/>',
  down: '<path d="m6 9 6 6 6-6"/>',
  warn: '<path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z"/><path d="M12 9v4M12 17h.01"/>',
};

let token = null;
const getToken = async () => { if (!token){ try { token = (await (await fetch('/token', { cache: 'no-store' })).json()).token; } catch (e) {} } return token; };
async function post(body, retried){
  try {
    const r = await fetch('/profiles', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Viewer-Token': (await getToken()) || '' }, body: JSON.stringify(body) });
    const j = await r.json().catch(() => ({}));
    if (j.error === 'bad token' && !retried){ token = null; return post(body, true); }
    return j;
  } catch (e) { return { error: 'Could not reach the viewer server.' }; }
}
const getJSON = async u => { try { return await (await fetch(u, { cache: 'no-store' })).json(); } catch (e) { return null; } };

// ---- shared state: profile list (+ login state), and this browser's picks ----
const DEF_KEY = 'faview-profile';
const picks = {};                       // sid -> profile id picked here (sent with the next message)
let list = null, auth = {};             // [{id,name,dir,login}], id -> {loggedIn,email,plan,…}
let autoLogin = '';                     // a profile just added: its row starts the login by itself
const subs = new Set();
const emit = () => subs.forEach(f => f());
function useProfiles(){
  const [, bump] = useState(0);
  useEffect(() => { const f = () => bump(n => n + 1); subs.add(f); if (!list) loadProfiles(); return () => subs.delete(f); }, []);
  return list || [];
}
export async function loadProfiles(withStatus){
  const j = await getJSON('/profiles' + (withStatus ? '?status=1' : ''));
  if (!j || !j.items) return;
  list = j.items; list.importable = j.importable || [];
  if (withStatus) j.items.forEach(p => { if (p.auth) auth[p.id] = p.auth; });
  emit();
}
export const pickedProfile = sid => picks[sid] || '';
const defaultProfile = () => { try { return localStorage.getItem(DEF_KEY) || ''; } catch (e) { return ''; } };
function pick(sid, id){
  picks[sid] = id;
  try { localStorage.setItem(DEF_KEY, id); } catch (e) {}
  emit();
}
const nameOf = id => ((list || []).find(p => p.id === id) || {}).name || id;
// plain scripts (sessmeta.js: new session) read the default from here
window.Profiles = { defaultId: () => (list && list.length > 1 ? defaultProfile() : '') };

// one login run: start it, poll status until it's in (or 3 min), offer the terminal if it fails
async function login(p, onState){
  onState('running');
  const j = await post({ op: 'login', id: p.id });
  if (j.error){ onState('failed', j.error); return; }
  for (let i = 0; i < 90; i++){
    await new Promise(r => setTimeout(r, 2000));
    const s = await post({ op: 'status', id: p.id });
    if (s.auth) { auth[p.id] = s.auth; emit(); }
    if (s.auth && s.auth.loggedIn){ onState('done'); return; }
    if (s.login === 'failed' || s.login === 'done'){ onState('failed'); return; }   // ended without a login
  }
  onState('failed');
}

// ---- Settings section ----
function ProfileRow({ p }){
  const a = auth[p.id];
  const [st, setSt] = useState('');      // '', running, done, failed
  const [err, setErr] = useState('');
  const [edit, setEdit] = useState(null);
  const doLogin = () => login(p, (s, e) => { setSt(s); setErr(e || ''); });
  useEffect(() => { if (autoLogin === p.id){ autoLogin = ''; doLogin(); } }, []);
  const act = async body => { const j = await post(body); if (j.error) setErr(j.error); else { setErr(''); loadProfiles(true); } };
  const dot = !a ? 'pf-dot' : a.loggedIn ? 'pf-dot on' : 'pf-dot off';
  return html`<div class="pf-row">
    <span class=${dot} aria-hidden="true"></span>
    <span class="pf-main">
      ${edit === null
        ? html`<b>${p.name}</b>`
        : html`<input class="pf-in" value=${edit} maxlength="40" aria-label=${t('Profile name')} onInput=${e => setEdit(e.target.value)}
            onKeyDown=${e => { e.stopPropagation(); if (e.key === 'Enter'){ act({ op: 'rename', id: p.id, name: edit }); setEdit(null); } if (e.key === 'Escape') setEdit(null); }}/>`}
      <small dir="ltr">${!a ? '…' : a.loggedIn ? [a.email, a.plan].filter(Boolean).join(' · ') : t('Not logged in')}</small>
      ${st === 'running' && html`<small class="pf-note">${t('Finish the login in the browser window that opened…')}</small>`}
      ${st === 'failed' && html`<small class="pf-note err">${t('Login did not finish here.')}
        <button class="pf-link" onClick=${() => act({ op: 'login-terminal', id: p.id })}>${t('Log in with Terminal')}</button></small>`}
      ${err && html`<small class="pf-note err">${t(err)}</small>`}
    </span>
    <span class="pf-acts">
      ${a && !a.loggedIn && html`<button class="btn" disabled=${st === 'running'} onClick=${doLogin}>${t('Log in')}</button>`}
      ${a && a.loggedIn && html`<button class="btn ghost" onClick=${() => act({ op: 'logout', id: p.id })}>${t('Log out')}</button>`}
      ${p.id !== 'main' && html`
        <button class="btn ghost" aria-label=${t('Rename')} onClick=${() => setEdit(p.name)}>${t('Rename')}</button>
        <button class="btn ghost" aria-label=${t('Remove from list')} data-tip=${t('Only removes it from this list. Its folder and login stay.')}
          onClick=${() => act({ op: 'remove', id: p.id })}>✕</button>`}
    </span>
  </div>`;
}

export function ProfilesSection(){
  useStore(['lang']);
  const ps = useProfiles();
  const [name, setName] = useState('');
  const [msg, setMsg] = useState('');
  useEffect(() => { loadProfiles(true); }, []);
  const add = async () => {
    if (!name.trim()) return;
    const j = await post({ op: 'create', name });
    if (j.error){ setMsg(j.error); return; }
    autoLogin = j.profile && j.profile.id; setName(''); setMsg(''); await loadProfiles(true);
  };
  const imp = async dir => {
    const j = await post({ op: 'import', dir });
    setMsg(j.error ? j.error : tr('Added') + (j.moved ? ' · ' + j.moved + ' ' + tr('sessions moved') : ''));
    loadProfiles(true);
  };
  return html`<section><h4>${t('Claude accounts')}</h4>
    <div class="hint">${t('Log in to several accounts, then pick one per message in the box below. History, settings and skills are shared.')}</div>
    ${ps.map(p => html`<${ProfileRow} key=${p.id} p=${p}/>`)}
    <div class="pf-add">
      <input class="pf-in" placeholder=${t('New account name, e.g. Work')} value=${name} maxlength="40"
        onInput=${e => setName(e.target.value)} onKeyDown=${e => { e.stopPropagation(); if (e.key === 'Enter') add(); }}/>
      <button class="btn" disabled=${!name.trim()} onClick=${add}>${t('Add and log in')}</button>
    </div>
    ${(ps.importable || []).map(d => html`<div class="pf-imp"><span class="pf-main"><b>${d.name}</b>
        <small dir="ltr">${d.email || t('Not logged in')}</small></span>
      <button class="btn ghost" onClick=${() => imp(d.dir)}>${t('Import')}</button></div>`)}
    ${msg && html`<div class="hint" role="status">${t(msg)}</div>`}
  </section>`;
}

// ---- composer chip ----
export function ProfileChip({ sid }){
  useStore(['lang']);
  const ps = useProfiles();
  const [open, setOpen] = useState(false);
  const [server, setServer] = useState('');
  const ref = useRef(null);
  useEffect(() => { setServer(''); if (sid) getJSON('/session-profile?sid=' + encodeURIComponent(sid)).then(j => j && j.profile && setServer(j.profile)); }, [sid]);
  useEffect(() => {
    if (!open) return;
    loadProfiles(true);
    const off = e => { if (ref.current && !ref.current.contains(e.target)) setOpen(false); };
    document.addEventListener('click', off); return () => document.removeEventListener('click', off);
  }, [open]);
  if (ps.length < 2) return null;            // one account: nothing to pick
  const cur = picks[sid] || server || 'main';
  const a = auth[cur];
  return html`<div class="cmp-menuwrap" ref=${ref}>
    <button class=${'cmp-chip pf-chip' + (a && !a.loggedIn ? ' cmp-hot' : '')} aria-haspopup="menu" aria-expanded=${String(open)}
      data-tip=${t('Account that sends your next message')} onClick=${e => { e.stopPropagation(); setOpen(!open); }}>
      <${Icon} d=${I.user} size=${14}/><span>${nameOf(cur)}</span><${Icon} d=${I.down} size=${12}/></button>
    ${open && html`<div class="cmp-menu" role="menu" onClick=${e => e.stopPropagation()}>
      <div class="cm-title">${t('Send as')}</div>
      ${ps.map(p => { const pa = auth[p.id]; return html`<button role="menuitemradio" aria-checked=${String(p.id === cur)} class=${'pf-opt' + (p.id === cur ? ' on' : '')}
        onClick=${() => { pick(sid, p.id); setOpen(false); }}>
        <span class=${'pf-dot' + (pa ? (pa.loggedIn ? ' on' : ' off') : '')}></span>
        <span>${p.name}</span><small dir="ltr">${pa ? (pa.loggedIn ? pa.email || '' : t('Not logged in')) : ''}</small></button>`; })}
      <div class="cm-note">${t('If the session is open in a terminal under another account, that tab restarts first.')}</div>
    </div>`}
  </div>`;
}

// ---- failed background run ----
const RUN_MSG = {
  not_logged_in: 'is not logged in. Your message was not sent.',
  usage_limit: 'hit its usage limit. Your message was not sent.',
  switch_failed: 'could not take over the terminal tab. Send again, or close the tab.',
};
export function RunErrorStrip({ sid, onResend }){
  useStore(['lang']);
  const ps = useProfiles();
  const [e, setE] = useState(null);
  const [st, setSt] = useState('');
  useEffect(() => {
    setE(null); if (!sid) return;
    let live = true;
    const poll = async () => { const j = await getJSON('/session-profile?sid=' + encodeURIComponent(sid)); if (live && j) setE(j.runError || null); };
    poll(); const id = setInterval(poll, 4000);
    return () => { live = false; clearInterval(id); };
  }, [sid]);
  useEffect(() => { if (e && e.kind === 'usage_limit') loadProfiles(true); }, [e && e.at]);
  if (!e || !RUN_MSG[e.kind]) return null;
  const p = ps.find(x => x.id === e.profile) || { id: e.profile, name: e.profile };
  const others = ps.filter(x => x.id !== e.profile && auth[x.id] && auth[x.id].loggedIn);
  return html`<div class="pf-strip" role="alert">
    <${Icon} d=${I.warn} size=${15}/>
    <span><b>${p.name}</b> ${t(RUN_MSG[e.kind])}</span>
    ${e.kind === 'not_logged_in' && html`<button class="btn" disabled=${st === 'running'}
      onClick=${() => login(p, s => { setSt(s); if (s === 'done') onResend && onResend(p.id); })}>
      ${st === 'running' ? t('Waiting for login…') : t('Log in')}</button>`}
    ${e.kind === 'usage_limit' && others.map(o => html`<button class="btn" onClick=${() => { pick(sid, o.id); onResend && onResend(o.id); }}>
      ${t('Send with')} ${o.name}</button>`)}
  </div>`;
}
