const $ = (s) => document.querySelector(s);

const state = { me: null, contacts: [], groups: [], panes: {} };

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

function renderContacts() {
  let html = '';
  for (const g of state.groups) {
    html += `<div class="conv-item" data-with="grupo:${esc(g)}">
      <span class="dot group"></span><span class="conv-name">${esc(g)}</span></div>`;
  }
  for (const c of state.contacts) {
    html += `<div class="conv-item" data-with="${esc(c.ip)}">
      <span class="dot ${c.online ? 'on' : 'off'}"></span>
      <span class="conv-name">${esc(c.name)}</span></div>`;
  }
  $('#contact-list').innerHTML = html;
  $('#contact-list').querySelectorAll('.conv-item').forEach((el) => {
    el.onclick = () => openChat(el.dataset.with);
  });
}

function renderOpen() {
  const ids = Object.keys(state.panes).filter((k) => k.startsWith('chat:'));
  const box = $('#open-chats');
  if (!ids.length) {
    box.innerHTML = '<div class="empty">nenhum chat aberto</div>';
    return;
  }
  box.innerHTML = ids.map((id) => {
    const p = state.panes[id];
    const withV = id.slice(5);
    return `<div class="conv-item open-chat" data-with="${esc(withV)}">
      <span class="dot on"></span>
      <span class="conv-name">${esc(p.title || withV)}</span>
      <button class="mini-close" data-close="${esc(withV)}" type="button">×</button></div>`;
  }).join('');
  box.querySelectorAll('.mini-close').forEach((b) => {
    b.onclick = (e) => {
      e.stopPropagation();
      closeChat(b.dataset.close);
    };
  });
  box.querySelectorAll('.open-chat').forEach((el) => {
    el.onclick = () => openChat(el.dataset.with);
  });
}

async function loadState() {
  try {
    const st = await api('/api/state');
    state.me = st.my_ip;
    state.contacts = st.contacts || [];
    state.groups = st.groups || [];
    $('#me').textContent = 'eu: ' + shortIP(state.me);
    renderContacts();
  } catch (e) { console.error('state', e); }
}

async function loadPanes() {
  try {
    const p = await api('/api/ui/panes');
    state.panes = p.panes || {};
    renderOpen();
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

$('#btn-add-contact').onclick = addContact;
$('#btn-join-group').onclick = joinGroup;

loadState();
loadPanes();
setInterval(loadState, 5000);
setInterval(loadPanes, 4000);
