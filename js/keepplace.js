// claude-perfect-ui · reload keeps your place: same session, same view, same scroll position
// Plain script (no build). Loads after data.js and wraps two globals (switchTo, renderWindow),
// so the rest of the code needs no change. Saved in localStorage for 12 hours.
(() => {
  const KEY = 'faview-place', MAX_AGE = 12 * 3600e3;
  let saved = null;
  try {
    const s = JSON.parse(localStorage.getItem(KEY) || 'null');
    if (s && Date.now() - s.t < MAX_AGE) saved = s;
  } catch (e) {}
  let restoreSid = saved && saved.sid, restoreView = saved && saved.view;
  setTimeout(() => { restoreSid = restoreView = null; }, 10000);   // never block saving for long (e.g. the view is gone)

  // ---------- save: where am I? ----------
  // anchor = the first message block visible under the top bar, and how far its top is from there
  function place(){
    if (!current || !view || !scroller || !turnsEl) return null;
    const c = cache[view], top = scroller.getBoundingClientRect().top + (document.querySelector('header.top')?.offsetHeight || 0);
    let anchor = null, off = 0;
    for (const n of turnsEl.children){
      if (!n.dataset || n.dataset.bi === undefined) continue;
      const r = n.getBoundingClientRect();
      if (r.bottom > top + 4){ anchor = +n.dataset.bi; off = Math.round(r.top - top); break; }
    }
    return { t: Date.now(), sid: current, view, bottom: atBottom(), anchor, off, shown: c ? c.shown : 0, blocks: c ? c.blocks.length : 0 };
  }
  function save(){
    if (restoreSid || restoreView) return;          // still restoring: don't overwrite the saved place
    const p = place(); if (!p) return;
    try { localStorage.setItem(KEY, JSON.stringify(p)); } catch (e) {}
  }
  let saveT = 0;
  const saveSoon = () => { clearTimeout(saveT); saveT = setTimeout(save, 250); };
  addEventListener('pagehide', save);
  addEventListener('beforeunload', save);
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'hidden') save(); });
  addEventListener('DOMContentLoaded', () => { const s = document.getElementById('scroller'); s && s.addEventListener('scroll', saveSoon, { passive: true }); });
  Store.sub(keys => { if (keys.has('current') || keys.has('view')) saveSoon(); });

  // ---------- restore: session first, then view, then scroll ----------
  const baseSwitchTo = switchTo;
  switchTo = function(sid){                         // eslint-disable-line no-global-assign
    if (restoreSid){
      const want = restoreSid; restoreSid = null;
      if ((sessions || []).some(s => s.sid === want)) sid = want;   // the saved session still exists
      else restoreView = null;
      baseSwitchTo.call(this, sid);
      if (restoreView && restoreView !== sid && restoreView.startsWith(sid + '.')) setView(restoreView);   // a subagent's view
      return;
    }
    return baseSwitchTo.apply(this, arguments);
  };

  const baseRender = renderWindow;
  renderWindow = function(key, keepScroll){         // eslint-disable-line no-global-assign
    // the first full render of the restored view: show enough history, then scroll to the anchor
    if (restoreView && key === restoreView && keepScroll === 'bottom' && saved && !saved.bottom && saved.anchor !== null){
      restoreView = null;
      const c = cache[key];
      if (c && saved.anchor < c.blocks.length){
        c.shown = Math.min(c.blocks.length, Math.max(c.shown, c.blocks.length - saved.anchor, saved.shown || 0));
        autoScroll = false;                         // you were reading back: don't jump to the newest
        const r = baseRender.call(this, key, 'keep');
        const go = () => {
          const n = turnsEl.querySelector('[data-bi="' + saved.anchor + '"]'); if (!n) return;
          const top = scroller.getBoundingClientRect().top + (document.querySelector('header.top')?.offsetHeight || 0);
          scroller.scrollTop += n.getBoundingClientRect().top - top - saved.off;
        };
        go(); requestAnimationFrame(go); setTimeout(go, 300);   // again after images / fonts settle
        return r;
      }
    }
    if (restoreView && key === restoreView && keepScroll === 'bottom') restoreView = null;   // was at the bottom: normal start
    return baseRender.apply(this, arguments);
  };
})();
