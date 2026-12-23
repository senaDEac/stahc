const $ = (s) => document.querySelector(s);

const state = {
  me: null,
  contacts: [],
  groups: [],
  convs: new Map(),
  active: null,
};

const shortIP = (ip) => {
  const i = String(ip).lastIndexOf('::');
  return i >= 0 ? ip.slice(i) : ip;
};
const nameOf = (ip) => {
  const c = state.contacts.find((c) => c.ip === ip);
  return c && c.name ? c.name : shortIP(ip);
};
const esc = (s) =>
  String(s).replace(/[&<>"']/g, (c) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[c]));
const fmtTime = (ts) =>
  new Date(ts).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });

const isGroupKey = (key) => key.startsWith('g:');
const withParam = (conv) => (conv.type === 'group' ? 'grupo:' + conv.id : conv.id);

function getConv(key) {
  let c = state.convs.get(key);
  if (c) return c;
  if (isGroupKey(key)) {
    const id = key.slice(2);
    c = { key, type: 'group', id, title: id, msgs: [], unread: 0, typing: '' };
  } else {
    c = { key, type: 'dm', id: key, title: nameOf(key), msgs: [], unread: 0, typing: '' };
  }
  state.convs.set(key, c);
  return c;
}

async function api(path, opts) {
  const r = await fetch(path, opts);
  if (r.status === 401) { location.href = '/login.html'; throw new Error('auth'); }
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}
const post = (path, body) =>
  api(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });

function contactOnline(ip) {
  const c = state.contacts.find((c) => c.ip === ip);
  return !!(c && c.online);
}

function renderSide() {
  const list = $('#contact-list');
  let html = '';
  for (const g of state.groups) {
    const key = 'g:' + g;
    const c = state.convs.get(key);
    const unread = c && c.unread ? `<span class="unread">${c.unread}</span>` : '';
    html += `<div class="conv-item ${state.active === key ? 'active' : ''}" data-key="${esc(key)}">
      <span class="dot group"></span><span class="conv-name">${esc(g)}</span>${unread}</div>`;
  }
  for (const c of state.contacts) {
    const key = c.ip;
    const conv = state.convs.get(key);
    const unread = conv && conv.unread ? `<span class="unread">${conv.unread}</span>` : '';
    html += `<div class="conv-item ${state.active === key ? 'active' : ''}" data-key="${esc(key)}">
      <span class="dot ${c.online ? 'on' : 'off'}"></span>
      <span class="conv-name">${esc(c.name)}</span>${unread}</div>`;
  }
  list.innerHTML = html;
  list.querySelectorAll('.conv-item').forEach((el) => {
    el.onclick = () => openConv(el.dataset.key);
  });
  updateHeader();
}

function updateHeader() {
  if (!state.active) {
    $('#conv-title').textContent = 'stahc Messenger';
    $('#conv-status').textContent = '';
    $('#btn-leave-group').classList.add('hidden');
    return;
  }
  const conv = getConv(state.active);
  $('#conv-title').textContent = conv.title;
  if (conv.type === 'group') {
    $('#conv-status').textContent = '';
    $('#btn-leave-group').classList.remove('hidden');
  } else {
    $('#conv-status').textContent = contactOnline(conv.id) ? 'Online' : 'Offline';
    $('#btn-leave-group').classList.add('hidden');
  }
}

function msgHTML(m) {
  const mine = m.dir === 'out';
  const who = mine ? 'eu' : nameOf(m.de);
  return `<div class="msg ${mine ? 'out' : 'in'}">
    <div class="meta">${esc(fmtTime(m.ts))} · ${esc(who)}</div>
    <div>${esc(m.texto)}</div></div>`;
}

function renderMessages() {
  if (!state.active) return;
  const conv = getConv(state.active);
  const box = $('#messages');
  box.innerHTML = conv.msgs.map(msgHTML).join('');
  renderTyping();
  box.scrollTop = box.scrollHeight;
}

function renderTyping() {
  if (!state.active) { $('#typing').textContent = ''; return; }
  const conv = getConv(state.active);
  $('#typing').textContent = conv.typing ? conv.typing + ' digitando…' : '';
}

async function loadHistory(conv) {
  try {
    const entries = await api('/api/history?with=' + encodeURIComponent(withParam(conv)) + '&n=100');
    conv.msgs = entries.map((h) => ({ dir: h.dir, de: h.de, texto: h.texto, ts: h.ts }));
    if (conv.key === state.active) renderMessages();
  } catch (e) {
    console.error('history', e);
  }
}

function openConv(key) {
  state.active = key;
  const conv = getConv(key);
  conv.unread = 0;
  conv.typing = '';
  $('#composer').classList.remove('hidden');
  renderSide();
  renderMessages();
  loadHistory(conv);
}

async function loadState() {
  try {
    const st = await api('/api/state');
    state.me = st.my_ip;
    state.contacts = st.contacts || [];
    state.groups = st.groups || [];
    renderSide();
  } catch (e) {
    console.error('state', e);
  }
}

// Notification nativa se houver (navegador); senão o servidor envia
// notify-send — o dedup por conversa evita aviso duplo.
function notify(title, text, conv) {
  if ('Notification' in window && Notification.permission === 'granted') {
    try { new Notification(title, { body: text }); return; } catch (e) {}
  }
  post('/api/notify', { conv: conv || '', title, body: text }).catch(() => {});
}
document.addEventListener('click', () => {
  if ('Notification' in window && Notification.permission === 'default') {
    Notification.requestPermission();
  }
}, { once: true });

function handleEvent(ev) {
  const key = ev.grupo ? 'g:' + ev.grupo : ev.de;
  const conv = getConv(key);
  if (conv.type === 'dm' && conv.title === shortIP(conv.id)) conv.title = nameOf(conv.id);
  if (ev.typing) {
    conv.typing = nameOf(ev.de);
    if (conv.key === state.active) renderTyping();
    setTimeout(() => {
      conv.typing = '';
      if (conv.key === state.active) renderTyping();
    }, 4000);
    return;
  }
  conv.msgs.push({ dir: 'in', de: ev.de, texto: ev.texto, ts: Date.now() });
  if (conv.msgs.length > 500) conv.msgs = conv.msgs.slice(-500);
  const active = conv.key === state.active;
  if (!active) {
    conv.unread++;
    renderSide();
  } else {
    renderMessages();
  }
  const title = conv.type === 'group' ? conv.id + ' · ' + nameOf(ev.de) : nameOf(ev.de);
  const convKey = conv.type === 'group' ? 'grupo:' + conv.id : conv.id;
  if (!active || document.hidden ||
      (typeof document.hasFocus === 'function' && !document.hasFocus())) {
    notify(title, ev.texto, convKey);
  }
}

function connectEvents() {
  // conv=* = curinga: esta página pode exibir qualquer conversa, então
  // o servidor delega os avisos a ela (que respeita foco/visibilidade)
  const es = new EventSource('/api/events?conv=*');
  es.onmessage = (e) => {
    try { handleEvent(JSON.parse(e.data)); } catch (err) { console.error('event', err); }
  };
  es.onerror = () => console.error('events reconnecting');
}

let lastTyping = 0;
function maybeTyping() {
  if (!state.active) return;
  const conv = getConv(state.active);
  if (conv.type !== 'dm') return;
  const now = Date.now();
  if (now - lastTyping < 3000) return;
  lastTyping = now;
  post('/api/typing', { to: conv.id }).catch(() => {});
}

async function send() {
  const input = $('#input');
  const text = input.value.trim();
  if (!text || !state.active) return;
  const conv = getConv(state.active);
  const body = conv.type === 'group' ? { group: conv.id, text } : { to: conv.id, text };
  try {
    await post('/api/send', body);
    conv.msgs.push({ dir: 'out', de: state.me, texto: text, ts: Date.now() });
    input.value = '';
    renderMessages();
  } catch (e) {
    alert('falha ao enviar: ' + e.message);
  }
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
    openConv('g:' + name.trim());
  } catch (e) { alert('falha ao entrar no grupo: ' + e.message); }
}

async function leaveGroup() {
  if (!state.active) return;
  const conv = getConv(state.active);
  if (conv.type !== 'group') return;
  try {
    await post('/api/groups/leave', { name: conv.id });
    state.active = null;
    $('#composer').classList.add('hidden');
    await loadState();
    renderMessages();
  } catch (e) { alert('falha ao sair do grupo: ' + e.message); }
}

$('#btn-add-contact').onclick = addContact;
$('#btn-join-group').onclick = joinGroup;
$('#btn-leave-group').onclick = leaveGroup;
$('#send').onclick = send;
$('#input').addEventListener('input', maybeTyping);
$('#input').addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault();
    send();
  }
});

loadState();
connectEvents();
setInterval(loadState, 5000);
