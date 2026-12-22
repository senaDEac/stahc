const $ = (s) => document.querySelector(s);

const state = { me: null, myName: '', contacts: [], groups: [], panes: {} };
const collapsed = new Set();

const esc = (s) =>
  String(s).replace(/[&<>"']/g, (c) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[c]));
const shortIP = (ip) => {
  const i = String(ip).lastIndexOf('::');
  return i >= 0 ? ip.slice(i) : ip;
};

async function api(path, opts) {
  const r = await fetch(path, opts);
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}
const post = (path, body) =>
  api(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });

const ICONS = '/assets/imgs/icons/';
const avatar = (icon) =>
  `<div class="contact-icon-wrap"><img src="${ICONS}${icon}.svg" width="18" height="18" alt=""></div>`;

function sectionHTML(key, title, count, itemsHTML) {
  const isCollapsed = collapsed.has(key);
  return `<div class="wlm-section" data-key="${esc(key)}">
    <div class="group-header" data-key="${esc(key)}">
      <span class="minus-box">${isCollapsed ? '+' : '-'}</span>
      <span>${esc(title)}${count != null ? ` (${count})` : ''}</span>
    </div>
    <div class="wlm-section-items"${isCollapsed ? ' style="display:none"' : ''}>${itemsHTML}</div>
  </div>`;
}

// status → boneco colorido (Invisível = offline/vermelho p/ os demais)
const STATUS_AVATAR = {
  'Disponível': 'avatar-online',
  'Ocupado': 'avatar-busy',
  'Ausente': 'avatar-away',
};
function contactRowHTML(c) {
  const icon = c.online
    ? ((c.status && STATUS_AVATAR[c.status]) || 'avatar-online')
    : 'avatar-offline';
  const tag = c.online ? '' : '<span class="contact-status-tag"> (Offline)</span>';
  const psm = c.psm ? `<span class="contact-psm"> ${esc(c.psm)}</span>` : '';
  const search = `${c.name} ${c.psm || ''} ${c.status || ''} ${c.ip}`.toLowerCase();
  return `<div class="contact-row" data-with="${esc(c.ip)}" data-search="${esc(search)}">
    ${avatar(icon)}
    <div class="contact-text">
      <span class="contact-name">${esc(c.name)}</span>${psm}${tag}
    </div>
  </div>`;
}

function groupRowHTML(name) {
  const search = `grupo ${name}`.toLowerCase();
  return `<div class="contact-row" data-with="grupo:${esc(name)}" data-search="${esc(search)}">
    ${avatar('avatar-group')}
    <div class="contact-text">
      <span class="contact-name">${esc(name)}</span>
      <span class="contact-msg"> conversa em grupo</span>
    </div>
  </div>`;
}

function paneRowHTML(withV, title) {
  const search = `${title || ''} ${withV}`.toLowerCase();
  return `<div class="contact-row" data-with="${esc(withV)}" data-search="${esc(search)}">
    ${avatar('avatar-online')}
    <div class="contact-text">
      <span class="contact-name">${esc(title || withV)}</span>
      <span class="contact-msg"> chat aberto</span>
      <button class="mini-close" data-close="${esc(withV)}" type="button" title="Fechar chat">×</button>
    </div>
  </div>`;
}

function renderList() {
  const online = state.contacts.filter((c) => c.online).length;
  let html = '';

  html += sectionHTML('c:contatos', 'Contatos', `${online}/${state.contacts.length}`,
    state.contacts.map(contactRowHTML).join('') ||
    '<div class="contact-row contact-empty">nenhum contato</div>');

  for (const g of state.groups) {
    html += sectionHTML('g:' + g, g, null, groupRowHTML(g));
  }

  const paneIds = Object.keys(state.panes).filter((k) => k.startsWith('chat:'));
  if (paneIds.length) {
    const items = paneIds.map((id) => {
      const p = state.panes[id];
      return paneRowHTML(id.slice(5), p.title);
    }).join('');
    html += sectionHTML('o:chats', 'Chats abertos', paneIds.length, items);
  }

  $('#contactListContainer').innerHTML = html;
  $('#friendsLabel').textContent = `Contatos (${state.contacts.length})`;
  bindItems();
  applyFilter();
}

function bindItems() {
  const box = $('#contactListContainer');
  box.querySelectorAll('.group-header').forEach((h) => {
    h.onclick = () => {
      const sec = h.closest('.wlm-section');
      const items = sec.querySelector('.wlm-section-items');
      const minus = h.querySelector('.minus-box');
      const key = sec.dataset.key;
      if (items.style.display === 'none') {
        items.style.display = '';
        collapsed.delete(key);
        minus.textContent = '-';
      } else {
        items.style.display = 'none';
        collapsed.add(key);
        minus.textContent = '+';
      }
    };
  });
  box.querySelectorAll('.contact-row').forEach((el) => {
    el.onclick = (e) => {
      if (e.target.closest('.mini-close')) return;
      box.querySelectorAll('.contact-row').forEach((r) => r.classList.remove('selected'));
      el.classList.add('selected');
      openChat(el.dataset.with);
    };
  });
  box.querySelectorAll('.mini-close').forEach((b) => {
    b.onclick = (e) => {
      e.stopPropagation();
      closeChat(b.dataset.close);
    };
  });
}

function applyFilter() {
  const term = ($('#contactSearchInput').value || '').toLowerCase().trim();
  $('#contactListContainer').querySelectorAll('.wlm-section').forEach((sec) => {
    let visible = 0;
    sec.querySelectorAll('.contact-row').forEach((el) => {
      const show = !term || (el.dataset.search || '').includes(term);
      el.style.display = show ? '' : 'none';
      if (show) visible++;
    });
    const empty = sec.querySelector('.contact-empty');
    if (empty) empty.style.display = term ? 'none' : '';
    sec.style.display = visible || (!term && empty) ? '' : 'none';
  });
}

async function loadState() {
  try {
    const st = await api('/api/state');
    state.me = st.my_ip;
    state.myName = st.my_name || '';
    state.myPsm = st.my_psm || '';
    state.myStatus = st.my_status || '';
    state.contacts = st.contacts || [];
    state.groups = st.groups || [];
    const nameEl = $('#me-name');
    if (document.activeElement !== nameEl) nameEl.textContent = state.myName || shortIP(state.me);
    const psmEl = $('#me-psm-text');
    if (psmEl && state.myPsm && document.activeElement !== psmEl) psmEl.textContent = state.myPsm;
    if (state.myStatus && STATUS_ICONS[state.myStatus]) applyStatus(state.myStatus);
    renderList();
  } catch (e) { console.error('state', e); }
}

async function loadPanes() {
  try {
    const p = await api('/api/ui/panes');
    state.panes = p.panes || {};
    renderList();
  } catch (e) { console.error('panes', e); }
}

function openChat(withV) {
  post('/api/ui/open', { with: withV }).catch((e) => alert('falha ao abrir chat: ' + e.message));
  setTimeout(loadPanes, 600);
}

function closeChat(withV) {
  post('/api/ui/close', { with: withV }).catch((e) => alert('falha ao fechar chat: ' + e.message));
  setTimeout(loadPanes, 600);
}

async function addContact() {
  const ip = prompt('IP fixo do contato (ex.: fd00:57ac::103)');
  if (!ip) return;
  const alias = prompt('Apelido (opcional)');
  const entry = alias ? alias.trim() + '|' + ip.trim() : ip.trim();
  try {
    await post('/api/contacts', { entry });
    await loadState();
  } catch (e) { alert('falha ao adicionar contato: ' + e.message); }
}

async function joinGroup() {
  const name = prompt('nome do grupo');
  if (!name || !name.trim()) return;
  try {
    await post('/api/groups/join', { name: name.trim() });
    await loadState();
  } catch (e) { alert('falha ao entrar no grupo: ' + e.message); }
}

/* ===== status local (sem propagação — só visual) ===== */
const STATUS_LIST = ['Disponível', 'Ocupado', 'Ausente', 'Invisível'];
const STATUS_ICONS = {
  'Disponível': 'status-online',
  'Ocupado': 'status-busy',
  'Ausente': 'status-away',
  'Invisível': 'status-invisible',
};
function applyStatus(label) {
  $('#currentStatusLabel').textContent = label;
  $('#currentStatusIcon').src = ICONS + STATUS_ICONS[label] + '.svg';
}
function setStatus(label) {
  if (!STATUS_ICONS[label]) return;
  applyStatus(label);
  try { localStorage.setItem('stahc-status', label); } catch (e) {}
  post('/api/profile', { status: label }).catch((e) => alert('falha ao salvar status: ' + e.message));
}
(function initStatus() {
  let saved = 'Disponível';
  try { saved = localStorage.getItem('stahc-status') || saved; } catch (e) {}
  if (!STATUS_ICONS[saved]) saved = 'Disponível';
  applyStatus(saved);

  const btn = $('#statusDropdownBtn');
  const menu = $('#statusMenu');
  const closeMenu = () => {
    menu.style.display = 'none';
    btn.classList.remove('active');
  };
  const toggleMenu = (e) => {
    e.stopPropagation();
    const open = menu.style.display === 'block';
    closeMenu();
    if (!open) {
      menu.style.display = 'block';
      btn.classList.add('active');
    }
  };
  btn.onclick = toggleMenu;
  menu.querySelectorAll('.status-item[data-status]').forEach((o) => {
    o.onclick = () => {
      setStatus(o.dataset.status);
      closeMenu();
    };
  });
  $('#optionsItem').onclick = closeMenu;
  document.addEventListener('click', closeMenu);
})();

/* ===== edição inline de perfil (nome + recado) ===== */
// contenteditable no lugar; Enter/blur salva via /api/profile,
// Escape cancela. Sem janelas de prompt.
function bindInlineEdit(el, field, emptyText) {
  if (!el) return;
  el.contentEditable = 'true';
  el.spellcheck = false;
  let original = '';
  el.addEventListener('focus', () => { original = el.textContent; });
  el.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') { e.preventDefault(); el.blur(); }
    if (e.key === 'Escape') { el.textContent = original; el.blur(); }
  });
  el.addEventListener('blur', () => {
    const v = el.textContent.trim();
    if (v === (original || '').trim()) return; // sem mudança — não posta
    const body = {};
    body[field] = v;
    post('/api/profile', body).then(() => {
      if (field === 'psm') el.textContent = v || emptyText || '';
      loadState();
    }).catch((err) => {
      el.textContent = original;
      alert('falha ao salvar: ' + err.message);
    });
  });
}
bindInlineEdit($('#me-name'), 'name');
bindInlineEdit($('#me-psm-text'), 'psm', 'online na malha stahc');

/* ===== foto de perfil (clique → escolher → zoom/arraste → salvar) ===== */
const AVATAR_FRAME_KEY = 'stahc-avatar-frame';
async function loadAvatarFrame() {
  // servidor é a fonte (localStorage do webview é volátil); cache local como fallback
  try {
    const r = await fetch('/api/avatar-frame');
    if (r.ok) {
      const v = await r.json();
      if (v && v.zoom) return v;
    }
  } catch (e) {}
  try { return JSON.parse(localStorage.getItem(AVATAR_FRAME_KEY) || 'null'); } catch (e) { return null; }
}
function saveAvatarFrame(zoom, fx, fy) {
  const v = { zoom, fx, fy };
  try { localStorage.setItem(AVATAR_FRAME_KEY, JSON.stringify(v)); } catch (e) {}
  fetch('/api/avatar-frame', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(v),
  }).catch(() => {});
}
function openAvatarEditor(file, onSave, saved) { // onSave(pngBlob, thumbBlob)
  const V = 200;          // viewport do editor
  const OUT = 256;        // resolução final enviada ao servidor
  const img = new Image();
  const objUrl = URL.createObjectURL(file);
  img.onload = () => {
    URL.revokeObjectURL(objUrl);
    const base = Math.max(V / img.width, V / img.height);
    let zoom = 1, ox = 0, oy = 0;
    const dims = () => ({ w: img.width * base * zoom, h: img.height * base * zoom });
    const centerFrac = () => {
      const { w, h } = dims();
      return { fx: (V / 2 - ox) / w, fy: (V / 2 - oy) / h };
    };
    const clamp = () => {
      const { w, h } = dims();
      ox = Math.min(0, Math.max(V - w, ox));
      oy = Math.min(0, Math.max(V - h, oy));
    };
    // restaura o último enquadramento salvo (zoom + centro normalizado)
    if (saved && saved.zoom >= 1 && saved.zoom <= 4) {
      zoom = saved.zoom;
      const { w, h } = dims();
      ox = V / 2 - (saved.fx || 0.5) * w;
      oy = V / 2 - (saved.fy || 0.5) * h;
      clamp();
    } else {
      const { w: w0, h: h0 } = dims();
      ox = (V - w0) / 2; oy = (V - h0) / 2;
    }

    // --- UI ---
    const ov = document.createElement('div');
    ov.style.cssText = 'position:fixed;inset:0;background:rgba(0,0,0,.45);z-index:9999;display:flex;align-items:center;justify-content:center';
    const box = document.createElement('div');
    box.style.cssText = 'background:#fff;border:1px solid #8e8f8f;border-radius:6px;padding:12px;box-shadow:0 4px 18px rgba(0,0,0,.35)';
    const cv = document.createElement('canvas');
    cv.width = cv.height = V;
    cv.style.cssText = 'display:block;border:1px solid #bbb;border-radius:4px;cursor:grab;background:#eee;touch-action:none';
    // barra de ferramentas em ícones: zoom −, zoom +, recentralizar
    const tools = document.createElement('div');
    tools.style.cssText = 'display:flex;align-items:center;gap:6px;margin-top:10px';
    const mkTool = (icon, title, fn) => {
      const b = document.createElement('button');
      b.type = 'button'; b.title = title;
      b.style.cssText = 'width:28px;height:28px;padding:4px;border:1px solid #8e8f8f;border-radius:4px;background:#f4f4f4;cursor:pointer;display:flex;align-items:center;justify-content:center';
      b.innerHTML = `<img src="${ICONS}${icon}.svg" width="18" height="18" alt="${title}">`;
      b.onclick = fn; return b;
    };
    const stepZoom = (d) => {
      const { fx, fy } = centerFrac();
      zoom = Math.min(4, Math.max(1, zoom + d));
      const { w, h } = dims();
      ox = V / 2 - fx * w; oy = V / 2 - fy * h;
      clamp(); draw();
    };
    const resetFrame = () => {
      zoom = 1;
      const { w, h } = dims();
      ox = (V - w) / 2; oy = (V - h) / 2;
      draw();
    };
    tools.appendChild(mkTool('zoom-out', 'Diminuir zoom', () => stepZoom(-0.25)));
    const slider = document.createElement('input');
    slider.type = 'range'; slider.min = '1'; slider.max = '4'; slider.step = '0.05';
    slider.value = String(zoom); slider.style.cssText = 'flex:1;min-width:80px';
    slider.title = 'Tamanho do zoom';
    slider.oninput = () => {
      const { fx, fy } = centerFrac();
      zoom = parseFloat(slider.value);
      const { w, h } = dims();
      ox = V / 2 - fx * w; oy = V / 2 - fy * h;
      clamp(); draw();
    };
    tools.appendChild(slider);
    tools.appendChild(mkTool('zoom-in', 'Aumentar zoom', () => stepZoom(0.25)));
    tools.appendChild(mkTool('reset-frame', 'Recentralizar', resetFrame));

    const ctx = cv.getContext('2d');
    const draw = () => {
      const { w, h } = dims();
      ctx.clearRect(0, 0, V, V);
      ctx.drawImage(img, ox, oy, w, h);
    };
    const close = () => ov.remove();
    const save = () => {
      // persiste o enquadramento para a próxima foto/edição
      const { fx, fy } = centerFrac();
      saveAvatarFrame(zoom, fx, fy);
      const out = document.createElement('canvas');
      out.width = out.height = OUT;
      const f = OUT / V;
      const { w, h } = dims();
      out.getContext('2d').drawImage(img, ox * f, oy * f, w * f, h * f);
      // miniatura 96px p/ propagar no heartbeat (PeerInfo.avatar)
      const th = document.createElement('canvas');
      th.width = th.height = 96;
      const tf = 96 / V;
      th.getContext('2d').drawImage(img, ox * tf, oy * tf, w * tf, h * tf);
      out.toBlob((blob) => {
        th.toBlob((t) => { close(); if (blob) onSave(blob, t); }, 'image/jpeg', 0.7);
      }, 'image/png');
    };

    const btns = document.createElement('div');
    btns.style.cssText = 'display:flex;gap:6px;margin-top:10px;justify-content:flex-end';
    const mkBtn = (txt, fn) => {
      const b = document.createElement('button');
      b.textContent = txt; b.type = 'button';
      b.style.cssText = 'padding:4px 14px;cursor:pointer';
      b.onclick = fn; return b;
    };
    box.appendChild(cv); box.appendChild(tools); btns.appendChild(mkBtn('Cancelar', close));
    btns.appendChild(mkBtn('Salvar', save)); box.appendChild(btns);
    ov.appendChild(box); document.body.appendChild(ov);

    let drag = null;
    cv.onpointerdown = (e) => { drag = { x: e.clientX - ox, y: e.clientY - oy }; cv.setPointerCapture(e.pointerId); };
    cv.onpointermove = (e) => { if (!drag) return; ox = e.clientX - drag.x; oy = e.clientY - drag.y; clamp(); draw(); };
    cv.onpointerup = cv.onpointercancel = () => { drag = null; };
    draw();
  };
  img.onerror = () => URL.revokeObjectURL(objUrl);
  img.src = objUrl;
}

(function initAvatar() {
  const img = $('#me-avatar');
  if (!img) return;
  const input = document.createElement('input');
  input.type = 'file';
  input.accept = 'image/png,image/jpeg,image/webp,image/gif';
  input.style.display = 'none';
  document.body.appendChild(input);
  img.style.cursor = 'pointer';
  const launchEditor = async (file) => {
    const frame = await loadAvatarFrame();
    openAvatarEditor(file, async (blob, thumb) => {
      try {
        const res = await fetch('/api/avatar', { method: 'POST', body: blob });
        if (!res.ok) throw new Error('HTTP ' + res.status);
        img.src = '/api/avatar?v=' + Date.now();
        if (thumb) {
          // propaga a miniatura pela malha (PeerInfo.avatar)
          fetch('/api/avatar-thumb', { method: 'POST', body: thumb }).catch(() => {});
        }
      } catch (e) {
        alert('falha ao enviar foto: ' + e.message);
      }
    }, frame);
  };
  img.onclick = () => openImagePicker(launchEditor);
  input.onchange = async () => {
    const f = input.files && input.files[0];
    input.value = '';
    if (!f) return;
    launchEditor(f);
  };
})();

/* ===== file picker próprio: grade de ícones + preview ===== */
function openImagePicker(onFile) {
  const ov = document.createElement('div');
  ov.className = 'fs-picker-overlay';
  ov.innerHTML = `
    <div class="fs-picker">
      <div class="fs-picker-head">
        <button class="fs-up" title="Pasta acima"><img src="${ICONS}arrow-up.svg"></button>
        <div class="fs-path"></div>
        <button class="fs-x" title="Fechar">&times;</button>
      </div>
      <div class="fs-picker-body">
        <div class="fs-grid"></div>
        <div class="fs-side">
          <div class="fs-preview"><img alt=""></div>
          <div class="fs-pname"></div>
        </div>
      </div>
      <div class="fs-picker-foot">
        <button class="fs-cancel">Cancelar</button>
        <button class="fs-ok" disabled>Escolher</button>
      </div>
    </div>`;
  document.body.appendChild(ov);
  const $ = (s) => ov.querySelector(s);
  const grid = $('.fs-grid'), pathEl = $('.fs-path');
  const prevImg = $('.fs-preview img'), prevName = $('.fs-pname');
  const okBtn = $('.fs-ok');
  let cur = { path: '', parent: '', dirs: [], images: [] };
  let sel = null; // path da imagem selecionada

  const close = () => ov.remove();
  const choose = async () => {
    if (!sel) return;
    try {
      const r = await fetch('/api/fs/file?path=' + encodeURIComponent(sel));
      if (!r.ok) throw new Error('HTTP ' + r.status);
      const blob = await r.blob();
      const name = sel.split('/').pop();
      close();
      onFile(new File([blob], name, { type: blob.type }));
    } catch (e) {
      alert('falha ao ler imagem: ' + e.message);
    }
  };

  const render = () => {
    grid.innerHTML = '';
    pathEl.textContent = cur.path || '/';
    pathEl.title = cur.path;
    $('.fs-up').disabled = !cur.parent;
    // pastas primeiro
    for (const d of cur.dirs) {
      const c = document.createElement('div');
      c.className = 'fs-cell fs-dir';
      c.innerHTML = `<img class="fs-ico" src="${ICONS}folder.svg"><span class="fs-name"></span>`;
      c.querySelector('.fs-name').textContent = d.name;
      c.title = d.path;
      c.onclick = () => navigate(d.path);
      grid.appendChild(c);
    }
    // imagens
    for (const im of cur.images) {
      const c = document.createElement('div');
      c.className = 'fs-cell fs-img';
      const thumb = document.createElement('img');
      thumb.loading = 'lazy';
      thumb.src = '/api/fs/file?path=' + encodeURIComponent(im.path);
      const nm = document.createElement('span');
      nm.className = 'fs-name'; nm.textContent = im.name;
      c.appendChild(thumb); c.appendChild(nm);
      c.title = im.path;
      c.onclick = () => {
        sel = im.path;
        grid.querySelectorAll('.fs-img.sel').forEach(x => x.classList.remove('sel'));
        c.classList.add('sel');
        prevImg.src = thumb.src;
        prevName.textContent = im.name;
        okBtn.disabled = false;
      };
      c.ondblclick = () => { sel = im.path; choose(); };
      grid.appendChild(c);
    }
    if (!cur.dirs.length && !cur.images.length) {
      const e = document.createElement('div');
      e.className = 'fs-empty';
      e.textContent = 'pasta vazia (sem subpastas ou imagens)';
      grid.appendChild(e);
    }
  };

  const navigate = async (p) => {
    sel = null; okBtn.disabled = true; prevImg.removeAttribute('src'); prevName.textContent = '';
    pathEl.textContent = 'carregando…';
    try {
      const r = await fetch('/api/fs/list?remember=1&path=' + encodeURIComponent(p || ''));
      const j = await r.json();
      if (!r.ok) throw new Error(j.erro || ('HTTP ' + r.status));
      cur = j; render();
    } catch (e) {
      pathEl.textContent = 'erro: ' + e.message;
    }
  };

  $('.fs-up').onclick = () => cur.parent && navigate(cur.parent);
  $('.fs-x').onclick = close;
  $('.fs-cancel').onclick = close;
  okBtn.onclick = choose;
  ov.addEventListener('click', (e) => { if (e.target === ov) close(); });
  const onKey = (e) => { if (e.key === 'Escape') { close(); document.removeEventListener('keydown', onKey); } };
  document.addEventListener('keydown', onKey);
  const origRemove = ov.remove.bind(ov);
  ov.remove = () => { document.removeEventListener('keydown', onKey); origRemove(); };

  navigate('');
}

/* ===== recados (local, persistido no servidor) ===== */
(function initRecados() {
  const box = $('#recados');
  let timer = null;
  const save = () => {
    clearTimeout(timer);
    timer = setTimeout(() => {
      fetch('/api/recado', { method: 'POST', body: box.value }).catch(() => {});
    }, 400);
  };
  fetch('/api/recado')
    .then((r) => (r.ok ? r.text() : ''))
    .then((t) => { box.value = t; })
    .catch(() => {});
  box.addEventListener('input', save);
})();

/* ===== colapso da barra Amigos ===== */
(function initFriendsToggle() {
  const body = $('.wlm-body');
  $('#toggleFriends').onclick = () => {
    const hidden = body.style.display === 'none';
    body.style.display = hidden ? '' : 'none';
    $('#friendsMinus').textContent = hidden ? '-' : '+';
  };
})();

/* ===== abas laterais (visual) ===== */
(function initTabs() {
  document.querySelectorAll('.tab-slot').forEach((t) => {
    t.onclick = () => {
      document.querySelectorAll('.tab-slot').forEach((x) => x.classList.remove('active'));
      t.classList.add('active');
    };
  });
})();

/* ===== menubar ===== */
(function initMenu() {
  const dropdowns = [];

  function makeDropdown(btn, menu) {
    const dd = {
      close() {
        menu.style.display = 'none';
        btn.classList.remove('active');
      },
    };
    btn.onclick = (e) => {
      e.stopPropagation();
      const open = menu.style.display === 'block';
      dropdowns.forEach((d) => d.close());
      if (!open) {
        menu.style.display = 'block';
        btn.classList.add('active');
      }
    };
    dropdowns.push(dd);
    return dd;
  }

  /* Arquivo */
  const arquivo = makeDropdown($('#menuArquivo'), $('#menuArquivoList'));
  $('#menuArquivoList').querySelectorAll('.status-item[data-menu]').forEach((o) => {
    o.onclick = (e) => {
      e.stopPropagation();
      console.log('menu Arquivo:', o.dataset.menu);
      arquivo.close();
    };
  });

  /* Ferramentas (Preferências expande inline) */
  const ferramentas = makeDropdown($('#menuFerramentas'), $('#menuFerramentasList'));
  const prefsWrap = $('#prefsSubWrap');
  const prefsSub = $('#menuPrefsSub');
  const hideSub = () => {
    prefsSub.style.display = 'none';
    prefsWrap.classList.remove('open');
  };
  prefsWrap.onclick = (e) => {
    e.stopPropagation();
    const open = prefsSub.style.display === 'block';
    hideSub();
    if (!open) {
      prefsSub.style.display = 'block';
      prefsWrap.classList.add('open');
    }
  };
  prefsSub.querySelectorAll('.status-item[data-pref]').forEach((o) => {
    o.onclick = (e) => {
      e.stopPropagation();
      console.log('preferência:', o.dataset.pref);
      ferramentas.close();
    };
  });
  $('#menuFerramentasList').querySelectorAll('.status-item[data-menu]').forEach((o) => {
    o.onclick = (e) => {
      e.stopPropagation();
      console.log('menu Ferramentas:', o.dataset.menu);
      ferramentas.close();
    };
  });

  document.addEventListener('click', () => {
    dropdowns.forEach((d) => d.close());
    hideSub();
  });

  document.querySelectorAll('.wlm-menu-item:not(.wlm-menu-dd)').forEach((m) => {
    m.onclick = () => {
      if (m.textContent.trim() === 'Contatos') addContact();
    };
  });
})();

/* ===== scrollbar ===== */
(function initScrollbar() {
  const list = $('#contactListContainer');
  const thumb = $('#scrollThumb');
  const track = thumb.parentElement;

  function update() {
    const { scrollTop, scrollHeight, clientHeight } = list;
    const trackH = track.clientHeight;
    if (scrollHeight <= clientHeight) {
      thumb.style.display = 'none';
      return;
    }
    thumb.style.display = '';
    const thumbH = Math.max(30, trackH * clientHeight / scrollHeight);
    const maxTop = trackH - thumbH;
    const ratio = scrollTop / (scrollHeight - clientHeight);
    thumb.style.height = thumbH + 'px';
    thumb.style.top = (maxTop * ratio) + 'px';
  }

  list.addEventListener('scroll', update, { passive: true });
  window.addEventListener('resize', update);

  $('#scrollUpBtn').onclick = () => list.scrollBy({ top: -40, behavior: 'smooth' });
  $('#scrollDownBtn').onclick = () => list.scrollBy({ top: 40, behavior: 'smooth' });

  let dragging = false, startY = 0, startScroll = 0;
  thumb.addEventListener('mousedown', (e) => {
    dragging = true; startY = e.clientY; startScroll = list.scrollTop;
    e.preventDefault();
  });
  document.addEventListener('mousemove', (e) => {
    if (!dragging) return;
    const trackH = track.clientHeight;
    const maxScroll = list.scrollHeight - list.clientHeight;
    const maxThumb = trackH - thumb.clientHeight;
    if (maxThumb <= 0 || maxScroll <= 0) return;
    list.scrollTop = startScroll + (e.clientY - startY) * (maxScroll / maxThumb);
  });
  document.addEventListener('mouseup', () => { dragging = false; });

  track.addEventListener('mousedown', (e) => {
    if (thumb.contains(e.target)) return;
    const rect = track.getBoundingClientRect();
    const ratio = (e.clientY - rect.top - thumb.clientHeight / 2) / (rect.height - thumb.clientHeight);
    list.scrollTop = ratio * (list.scrollHeight - list.clientHeight);
  });

  update();
  setTimeout(update, 300);
})();

/* ===== ações ===== */
$('#addContactBtn').onclick = addContact;
$('#contactSearchInput').addEventListener('input', applyFilter);
$('#searchBtn').onclick = () => $('#contactSearchInput').focus();

loadState();
loadPanes();
setInterval(loadState, 5000);
setInterval(loadPanes, 4000);

/* ===== rail de abas deslizante ===== */
(function initTabRail() {
  const strip = $('#tabStrip');
  const prevBtn = $('#railPrev');
  const nextBtn = $('#railNext');
  if (!strip || !prevBtn || !nextBtn) return;
  const slots = Array.from(strip.querySelectorAll('.tab-slot'));
  const step = slots.length ? slots[0].offsetWidth : 44;
  let index = slots.findIndex((s) => s.classList.contains('active'));
  if (index < 0) index = 0;

  const go = (i) => {
    index = (i + slots.length) % slots.length;
    strip.style.transform = `translateX(${-index * step}px)`;
    slots.forEach((s, j) => s.classList.toggle('active', j === index));
  };
  nextBtn.onclick = () => go(index + 1);
  prevBtn.onclick = () => go(index - 1);
  slots.forEach((s, j) => { s.onclick = () => go(j); });
})();

/* ===== recolher/expandir coluna de abas ===== */
(function initRailToggle() {
  const rail = $('#tabsRail');
  const btn = $('#railToggle');
  if (!rail || !btn) return;
  btn.onclick = () => {
    const collapsed = rail.classList.toggle('collapsed');
    btn.innerHTML = collapsed ? '&#187;' : '&#171;';
    btn.title = collapsed ? 'Expandir painel' : 'Recolher painel';
  };
})();
