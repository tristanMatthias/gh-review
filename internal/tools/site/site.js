// Search: ⌘K / ctrl+K or / opens it; the index (search.json) lists every
// guide, package and feature, generated with the site.
(() => {
  const root = document.querySelector('meta[name="root"]').content;
  const dialog = document.getElementById('search');
  const input = dialog.querySelector('input');
  const list = dialog.querySelector('ul');
  let index = null, results = [], sel = 0;

  const esc = s => s.replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));

  async function open() {
    if (!index) index = await (await fetch(root + 'search.json')).json();
    dialog.showModal();
    input.select();
    run();
  }

  function score(e, words) {
    let s = 0;
    const t = e.t.toLowerCase(), p = (e.p || '').toLowerCase(), x = (e.x || '').toLowerCase(), k = (e.k || '').toLowerCase();
    for (const w of words) {
      if (t.startsWith(w)) s += 12;
      else if (t.includes(w)) s += 8;
      else if (k === w) s += 8;
      else if (p.includes(w)) s += 3;
      else if (x.includes(w)) s += 1;
      else return 0;
    }
    return s;
  }

  function run() {
    const words = input.value.toLowerCase().split(/\s+/).filter(Boolean);
    results = words.length
      ? index.map(e => [score(e, words), e]).filter(([s]) => s > 0).sort((a, b) => b[0] - a[0]).slice(0, 12).map(([, e]) => e)
      : index.filter(e => !e.p).slice(0, 12);
    sel = 0;
    draw();
  }

  function draw() {
    list.innerHTML = results.length ? results.map((e, i) => `
      <li${i === sel ? ' class="sel"' : ''}><a href="${root + e.u}">
        <span class="ic">${e.i || '📘'}</span>
        <span class="t">${esc(e.t)}${e.p ? `<small>${esc(e.p)}</small>` : ''}</span>
        ${e.k ? `<kbd>${esc(e.k)}</kbd>` : ''}
      </a></li>`).join('') : '<li class="none">Nothing found</li>';
    list.querySelector('.sel')?.scrollIntoView({ block: 'nearest' });
  }

  input.addEventListener('input', run);
  input.addEventListener('keydown', e => {
    if (e.key === 'ArrowDown' || (e.ctrlKey && e.key === 'n')) { sel = Math.min(sel + 1, results.length - 1); draw(); e.preventDefault(); }
    if (e.key === 'ArrowUp' || (e.ctrlKey && e.key === 'p')) { sel = Math.max(sel - 1, 0); draw(); e.preventDefault(); }
    if (e.key === 'Enter' && results[sel]) location.href = root + results[sel].u;
  });
  dialog.addEventListener('click', e => { if (e.target === dialog) dialog.close(); });
  document.querySelectorAll('[data-search]').forEach(b => b.addEventListener('click', open));
  document.addEventListener('keydown', e => {
    const typing = /INPUT|TEXTAREA/.test(document.activeElement.tagName);
    if ((e.key === 'k' && (e.metaKey || e.ctrlKey)) || (e.key === '/' && !typing)) { e.preventDefault(); open(); }
  });
  if (/Mac|iPhone|iPad/.test(navigator.platform)) document.querySelectorAll('.mod').forEach(m => m.textContent = '⌘');
})();

// The home page tour: the terminal stays put while you scroll, and each
// stretch of scrolling selects the next feature in the list, playing it.
(() => {
  const tour = document.querySelector('.tour');
  if (!tour) return;
  const items = [...tour.querySelectorAll('.steps-list li')];
  const img = tour.querySelector('.terminal img');
  const wide = matchMedia('(min-width: 900px)');
  let current = null;

  function select(step) {
    if (step === current) return;
    current = step;
    items.forEach((li, i) => li.classList.toggle('active', i === step));
    const src = step < 0 ? img.dataset.home : items[step].dataset.anim;
    img.src = src; // assigning restarts the animation
  }

  function range() { return tour.offsetHeight - innerHeight; }

  function onScroll() {
    if (!wide.matches) return;
    const p = Math.min(Math.max((scrollY - tour.offsetTop) / range(), 0), 0.9999);
    select(Math.floor(p * (items.length + 1)) - 1);
  }

  items.forEach((li, i) => li.querySelector('button').addEventListener('click', () => {
    if (!wide.matches) return;
    scrollTo({ top: tour.offsetTop + ((i + 1.5) / (items.length + 1)) * range(), behavior: 'smooth' });
  }));
  addEventListener('scroll', onScroll, { passive: true });
  addEventListener('resize', onScroll);
  onScroll();
})();
