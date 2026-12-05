// claude-perfect-ui · polling session files
// Plain script (no build). Files share globals and load in order from index.html.
// ---------- data ----------
async function fetchText(path){
  try { const r=await fetch(path+'?_='+Date.now(),{cache:'no-store'}); return r.ok ? await r.text() : null; } catch(e){ return null; }
}
// A new background session has no transcript for the first seconds (Claude is still starting),
// so the watcher does not list it yet. Show a placeholder tab at once; the real row replaces it.
let pendingNew=[];
function mergePending(){
  const now=Date.now();
  pendingNew=pendingNew.filter(p=>!sessions.some(s=>s.sid===p.sid) && now-p.at<120000);
  for (const p of pendingNew) sessions.unshift({ sid:p.sid, label:p.label, mtime:now/1000, tok:0, last:0, ctx:0, nag:0, nrun:0,
    title:'', cwd:p.cwd, busy:true, phase:'starting', since:p.at/1000, model:'', open:true, psince:0, pending:true });
}
function addPendingSession(sid, cwd, text){
  const label=(text||'').replace(/\s+/g,' ').trim().slice(0,40) || sid.slice(0,8);
  pendingNew.push({ sid, cwd, label, at:Date.now() });
  sessions=sessions.filter(s=>s.sid!==sid); mergePending();
  switchTo(sid);
}
async function loadIndex(){
  const txt=await fetchText('sessions/index.tsv'); if (txt===null) return;
  sessions=txt.trim().split('\n').filter(Boolean).map(l=>{
    const [sid,label,mtime,tok,last,ctx,nag,nrun,title,cwd,busy,phase,since,model,open,psince]=l.split('\t');
    return { sid, label:label||sid.slice(0,8), mtime:+mtime||0, tok:+tok||0, last:+last||0, ctx:+ctx||0, nag:+nag||0, nrun:+nrun||0, title:title||'', cwd:cwd||'', busy:busy==='1', phase:phase||'', since:+since||0, model:model||'', open:open!=='0', psince:+psince||0 };
  }).sort((a,b)=>b.mtime-a.mtime);
  mergePending();
  if (!current && sessions.length) switchTo(sessions[0].sid);
  // The index is rewritten every cycle; a watcher restart or a half-written file can miss the open
  // session for a moment. Never jump on that: only leave if it has been gone for 30s straight.
  if (current && !sessions.find(s=>s.sid===current) && sessions.length){
    loadIndex.gone ||= {}; loadIndex.gone[current] ||= Date.now();
    if (Date.now() - loadIndex.gone[current] > 30000){ delete loadIndex.gone[current]; switchTo(sessions[0].sid); }
  } else if (loadIndex.gone) delete loadIndex.gone[current];
  await loadAgents();
  buildTabs(); renderAgents();
}
async function loadAgents(){
  const cur=sessions.find(s=>s.sid===current);
  if (!cur || !cur.nag){ agents[current]=[]; return; }
  const txt=await fetchText('sessions/'+current+'.agents.tsv'); if (txt===null) return;
  const now=Date.now()/1000;
  const changed = loadAgents.last?.[current] !== txt;
  (loadAgents.last ||= {})[current] = txt;
  if (changed) setTimeout(()=>{ if (cache[view]) renderWindow(view); }, 0);   // Open buttons / status dots
  agents[current]=txt.trim().split('\n').filter(Boolean).map(l=>{
    const [aid,desc,type,model,mtime,fin,tok,tools,tid,phase,since,psince]=l.split('\t');
    return { aid, desc, type, model, mtime:+mtime, fin:fin==='1', tok:+tok||0, tools:+tools||0, tid, running:fin!=='1' && now-(+mtime)<60, phase:phase||'', since:+since||0, psince:+psince||0 };
  });
}
async function loadCurrent(){
  if (!view) return;
  const key=view, md=await fetchText('sessions/'+key+'.md'); if (md===null || key!==view) return;
  let c=cache[key]; if (!c) c=cache[key]={ raw:null, blocks:[], shown:0 };
  if (md===c.raw){ c.shrink=0; return; }
  // A file that suddenly comes back empty or much shorter is usually mid-rewrite (watcher restart,
  // server restart): keep what we show unless it stays that way for 3 polls in a row.
  if (c.raw && c.raw.length > 200 && md.length < c.raw.length * 0.5){
    if ((c.shrink = (c.shrink || 0) + 1) < 3) return;
  }
  c.shrink=0;
  const first=c.raw===null, prev=c.blocks.length;
  c.raw=md; c.blocks=buildBlocks(parseEvents(md));
  if (first){ c.shown=Math.min(c.blocks.length,PAGE()); renderWindow(key,'bottom'); return; }
  const grew=c.blocks.length-prev;
  if (grew>0){ if (!autoScroll && !atBottom()) newCnt+=grew; c.shown=Math.min(c.blocks.length, c.shown+grew); renderWindow(key,null,grew); paintDock(); }
  else { if (c.blocks.length<c.shown) c.shown=Math.min(c.blocks.length,PAGE()); renderWindow(key); }
}
async function tick(){ await loadIndex(); await loadCurrent(); }
