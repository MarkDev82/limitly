/* limitly: the website's script. Progressive enhancement: the page reads fine without it.
   No dependencies, no inline code (the Content-Security-Policy allows scripts from this folder only). */
(() => {
  'use strict';

  const root = document.documentElement;
  root.classList.add('js');
  const reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  const $ = (s, el = document) => el.querySelector(s);
  const $$ = (s, el = document) => Array.from(el.querySelectorAll(s));
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

  // ---- the "copied" announcement, and the copy buttons ----
  const status = document.createElement('p');
  status.className = 'sr-only';
  status.setAttribute('role', 'status');
  document.body.appendChild(status);

  $$('[data-copy]').forEach((btn) => {
    btn.hidden = false;
    const label = btn.textContent;
    btn.addEventListener('click', async () => {
      const target = $(btn.dataset.copy);
      if (!target) return;
      let ok = false;
      try {
        await navigator.clipboard.writeText(target.textContent.trim());
        ok = true;
      } catch (e) {
        const range = document.createRange();
        range.selectNodeContents(target);
        const sel = window.getSelection();
        sel.removeAllRanges();
        sel.addRange(range);
        try { ok = document.execCommand('copy'); } catch (e2) { ok = false; }
      }
      if (!ok) return; // the text stays selected: the person can copy it by hand
      btn.dataset.state = 'done';
      btn.textContent = btn.dataset.done;
      status.textContent = btn.dataset.done;
      setTimeout(() => {
        btn.textContent = label;
        delete btn.dataset.state;
        status.textContent = '';
      }, 1800);
    });
  });

  // ---- tabs: the install ways and the tour ----
  function initTabs(box) {
    const panels = Array.from(box.children).filter((c) => c.dataset.tabLabel);
    if (panels.length < 2) return;
    const list = document.createElement('div');
    list.className = 'tabs__list';
    list.setAttribute('role', 'tablist');
    list.setAttribute('aria-label', box.dataset.label || '');
    const tabs = panels.map((panel, i) => {
      const b = document.createElement('button');
      b.type = 'button';
      b.className = 'tab';
      b.id = 'tab-' + panel.id;
      b.setAttribute('role', 'tab');
      b.setAttribute('aria-controls', panel.id);
      b.textContent = panel.dataset.tabLabel;
      panel.setAttribute('role', 'tabpanel');
      panel.setAttribute('aria-labelledby', b.id);
      b.addEventListener('click', () => select(i, false));
      list.appendChild(b);
      return b;
    });
    box.insertBefore(list, panels[0]);
    function select(i, focus) {
      tabs.forEach((b, j) => {
        b.setAttribute('aria-selected', j === i ? 'true' : 'false');
        b.tabIndex = j === i ? 0 : -1;
        panels[j].hidden = j !== i;
      });
      if (focus) tabs[i].focus();
    }
    list.addEventListener('keydown', (e) => {
      const i = tabs.indexOf(document.activeElement);
      if (i < 0) return;
      let n = -1;
      if (e.key === 'ArrowRight') n = (i + 1) % tabs.length;
      else if (e.key === 'ArrowLeft') n = (i + tabs.length - 1) % tabs.length;
      else if (e.key === 'Home') n = 0;
      else if (e.key === 'End') n = tabs.length - 1;
      if (n >= 0) { e.preventDefault(); select(n, true); }
    });
    box.selectTab = (id) => {
      const i = panels.findIndex((p) => p.id === id);
      if (i < 0) return false;
      select(i, false);
      return true;
    };
    select(0, false);
  }
  const tabBoxes = $$('[data-tabs]');
  tabBoxes.forEach(initTabs);
  function openHash() {
    const id = decodeURIComponent(location.hash.slice(1));
    if (!id) return;
    for (const box of tabBoxes) {
      if (box.selectTab && box.selectTab(id)) {
        const panel = document.getElementById(id);
        if (panel) panel.scrollIntoView({ block: 'start' });
        return;
      }
    }
  }
  window.addEventListener('hashchange', openHash);
  openHash();

  // ---- the terminal of the hero ----
  const term = $('[data-term]');
  const TABS = ['Usage', 'Tokens', 'History', 'Settings'];
  const RANGES = ['24h', '7d', '30d', '90d'];
  const SIZES = ['lg', 'md', 'sm'];

  if (term) initTerm(term);

  function initTerm(term) {
    const frames = $('[data-frames]', term);
    const layer = $('[data-layer]', term);
    const desc = $('[data-desc]', term);
    const typed = $('[data-typed]', term);
    const pauseBtn = $('.term__pause', term);
    const state = { tab: 0, range: '7d', remaining: false, user: false, paused: false };
    const cache = new Map();
    let inView = false;
    let ready = false;
    let timer = null;
    let busy = false;

    const sizeOf = (pre) => (pre.className.match(/frame-(lg|md|sm)/) || [])[1];
    $$('pre.frame', frames).forEach((p) => cache.set(sizeOf(p) + '/usage', p.outerHTML));

    const viewName = () => {
      const t = TABS[state.tab];
      if (t === 'Usage') return state.remaining ? 'usage-left' : 'usage';
      if (t === 'History') return 'history-' + state.range;
      return t.toLowerCase();
    };
    async function load(size, view) {
      const key = size + '/' + view;
      if (cache.has(key)) return cache.get(key);
      const res = await fetch('/assets/frames/' + key + '.frame');
      if (!res.ok) throw new Error(key + ': ' + res.status);
      const html = await res.text();
      cache.set(key, html);
      return html;
    }
    const visibleFrame = () => $$('pre.frame', frames).find((p) => p.offsetParent !== null);

    // the clickable regions of the app become real buttons laid over the text
    function buildLayer(refocus) {
      const hadFocus = layer.contains(document.activeElement);
      layer.textContent = '';
      const pre = visibleFrame();
      if (!pre) return;
      let regions = [];
      try { regions = JSON.parse(pre.dataset.regions || '[]'); } catch (e) { regions = []; }
      const place = (b, r) => {
        b.style.setProperty('--x', r.x0);
        b.style.setProperty('--y', r.y);
        b.style.setProperty('--w', r.x1 - r.x0);
      };
      const tablist = document.createElement('div');
      tablist.setAttribute('role', 'tablist');
      tablist.setAttribute('aria-label', term.dataset.lTabs || '');
      const tabButtons = [];
      regions.forEach((r) => {
        const b = document.createElement('button');
        b.type = 'button';
        place(b, r);
        if (r.kind === 'tab') {
          b.setAttribute('role', 'tab');
          b.setAttribute('aria-label', TABS[r.arg]);
          b.setAttribute('aria-selected', r.arg === state.tab ? 'true' : 'false');
          b.tabIndex = r.arg === state.tab ? 0 : -1;
          b.dataset.tab = r.arg;
          b.addEventListener('click', () => setTab(r.arg, true));
          tablist.appendChild(b);
          tabButtons.push(b);
        } else if (r.kind === 'range') {
          b.setAttribute('aria-label', RANGES[r.arg]);
          b.setAttribute('aria-pressed', RANGES[r.arg] === state.range ? 'true' : 'false');
          b.addEventListener('click', () => setRange(RANGES[r.arg], true));
          layer.appendChild(b);
        } else if (r.kind === 'display') {
          b.setAttribute('aria-label', term.dataset.lDisplay || '');
          b.setAttribute('aria-pressed', state.remaining ? 'true' : 'false');
          b.addEventListener('click', () => toggleDisplay(true));
          layer.appendChild(b);
        }
      });
      layer.insertBefore(tablist, layer.firstChild);
      tablist.addEventListener('keydown', (e) => {
        const i = tabButtons.indexOf(document.activeElement);
        if (i < 0) return;
        if (e.key === 'ArrowRight') { e.preventDefault(); setTab((state.tab + 1) % TABS.length, true, true); }
        else if (e.key === 'ArrowLeft') { e.preventDefault(); setTab((state.tab + TABS.length - 1) % TABS.length, true, true); }
      });
      if (refocus && hadFocus) {
        const sel = tabButtons.find((b) => b.getAttribute('aria-selected') === 'true');
        if (sel) sel.focus();
      }
    }

    async function show(announce, refocus) {
      if (busy) return;
      busy = true;
      try {
        const view = viewName();
        const html = (await Promise.all(SIZES.map((s) => load(s, view)))).join('');
        if (!reduce) { frames.dataset.state = 'fade'; await sleep(120); }
        frames.innerHTML = html;
        buildLayer(refocus);
        delete frames.dataset.state;
        if (announce) desc.textContent = term.dataset['d' + TABS[state.tab]] || '';
      } catch (e) {
        delete frames.dataset.state; // the old picture stays: nothing to announce
      } finally {
        busy = false;
      }
    }
    function setTab(i, announce, refocus) { state.tab = i; return show(announce, refocus); }
    function setRange(r, announce) { state.range = r; return TABS[state.tab] === 'History' ? show(announce, true) : null; }
    function toggleDisplay(announce) { state.remaining = !state.remaining; return TABS[state.tab] === 'Usage' ? show(announce, true) : null; }

    // keys, while the focus is in the terminal
    term.addEventListener('keydown', (e) => {
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      if (e.key >= '1' && e.key <= '4') { e.preventDefault(); setTab(Number(e.key) - 1, true, true); }
      else if (e.key === '[') { e.preventDefault(); setRange(RANGES[Math.max(0, RANGES.indexOf(state.range) - 1)], true); }
      else if (e.key === ']') { e.preventDefault(); setRange(RANGES[Math.min(RANGES.length - 1, RANGES.indexOf(state.range) + 1)], true); }
      else if (e.key === 'v' || e.key === 'V') { e.preventDefault(); toggleDisplay(true); }
    });

    // the tour: a tab every few seconds, until the person touches the terminal, or asks it to stop
    function tick() { setTab((state.tab + 1) % TABS.length, false); }
    function sync() {
      const run = !reduce && ready && inView && !state.user && !state.paused && !document.hidden;
      if (run && !timer) timer = setInterval(tick, 5200);
      if (!run && timer) { clearInterval(timer); timer = null; }
      if (pauseBtn) {
        const stopped = state.user || state.paused;
        pauseBtn.textContent = stopped ? pauseBtn.dataset.play : pauseBtn.dataset.pause;
        pauseBtn.setAttribute('aria-pressed', stopped ? 'true' : 'false');
      }
    }
    const touch = () => { if (!state.user) { state.user = true; sync(); } };
    term.addEventListener('pointerdown', touch);
    term.addEventListener('keydown', touch);
    term.addEventListener('focusin', touch);
    document.addEventListener('visibilitychange', sync);
    if (pauseBtn && !reduce) {
      pauseBtn.hidden = false;
      pauseBtn.addEventListener('click', () => {
        if (state.user || state.paused) { state.user = false; state.paused = false; }
        else state.paused = true;
        sync();
      });
    }

    // the first view: "limitly" is typed, then the panel appears
    async function intro() {
      if (!reduce) {
        typed.textContent = '';
        for (const ch of 'limitly') { typed.textContent += ch; await sleep(80); }
        await sleep(240);
      }
      frames.removeAttribute('data-state');
      ready = true;
      sync();
    }
    buildLayer(false);
    desc.textContent = term.dataset.dUsage || '';
    if (!reduce) { typed.textContent = ''; frames.dataset.state = 'hidden'; }
    let started = false;
    const io = new IntersectionObserver((entries) => {
      inView = entries[0].isIntersecting;
      if (inView && !started) { started = true; intro(); } else sync();
    }, { threshold: 0.3 });
    io.observe(term);
    if (typeof ResizeObserver !== 'undefined') {
      let last = 0;
      new ResizeObserver(() => {
        const pre = visibleFrame();
        const w = pre ? sizeOf(pre) : '';
        if (w !== last) { last = w; buildLayer(false); }
      }).observe($('.term__body', term));
    }
  }

  // the Usage tab of the tour shows the hero's own frames
  const clone = $('[data-clone-hero] [data-tour-frames]');
  const heroFrames = term && $('[data-frames]', term);
  if (clone && heroFrames) {
    clone.innerHTML = $$('pre.frame', heroFrames).map((p) => p.outerHTML).join('');
  }

  // ---- sections appear softly, once; the header link of the section in view is marked ----
  if ('IntersectionObserver' in window) {
    const seen = new IntersectionObserver((entries) => {
      entries.forEach((e) => { if (e.isIntersecting) { e.target.classList.add('in'); seen.unobserve(e.target); } });
    }, { rootMargin: '0px 0px -8% 0px' });
    $$('.reveal').forEach((el) => seen.observe(el));

    const links = new Map($$('.nav__sec').map((a) => [a.getAttribute('href').slice(1), a]));
    const current = new IntersectionObserver((entries) => {
      entries.forEach((e) => {
        const a = links.get(e.target.id);
        if (!a) return;
        if (e.isIntersecting) {
          links.forEach((l) => l.removeAttribute('aria-current'));
          a.setAttribute('aria-current', 'true');
        }
      });
    }, { rootMargin: '-45% 0px -50% 0px' });
    links.forEach((_, id) => { const s = document.getElementById(id); if (s) current.observe(s); });
  } else {
    $$('.reveal').forEach((el) => el.classList.add('in'));
  }
})();
