const $ = (s) => document.querySelector(s);

// Chat de uma conversa só: ?with=<ip> (DM) ou ?with=grupo:<nome>.
const params = new URLSearchParams(location.search);
const WITH = params.get('with') || '';
const IS_GROUP = WITH.startsWith('grupo:');
const TARGET = IS_GROUP ? WITH.slice(6) : WITH;
const HISTORY_WITH = IS_GROUP ? 'grupo:' + TARGET : TARGET;

const state = { me: null, contacts: [], title: '', msgs: [], typing: '' };

const shortIP = (ip) => {
  const i = String(ip).lastIndexOf('::');
  return i >= 0 ? ip.slice(i) : ip;
};
const esc = (s) =>
  String(s).replace(/[&<>"']/g, (c) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[c]));
const fmtTime = (ts) =>
  new Date(ts).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });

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

function nameOf(ip) {
  const c = state.contacts.find((c) => c.ip === ip);
  return c && c.name ? c.name : shortIP(ip);
}

function msgHTML(m) {
  const mine = m.dir === 'out';
  const who = mine ? 'eu' : (IS_GROUP ? nameOf(m.de) : '');
  return `<div class="msg ${mine ? 'out' : 'in'}">
    <div class="meta">${esc(fmtTime(m.ts))}${who ? ' · ' + esc(who) : ''}</div>
    <div>${esc(m.texto)}</div></div>`;
}

function render() {
  $('#conv-title').textContent = state.title || shortIP(TARGET);
  $('#conv-status').textContent = IS_GROUP ? '' :
    (state.online ? 'Online' : 'Offline');
  $('#messages').innerHTML = state.msgs.map(msgHTML).join('');
  $('#typing').textContent = state.typing ? state.typing + ' digitando…' : '';
  const box = $('#messages');
  box.scrollTop = box.scrollHeight;
}

function relevant(ev) {
  if (IS_GROUP) return ev.grupo === TARGET;
  return !ev.grupo && ((ev.de === TARGET && ev.para === state.me) ||
                       (ev.de === state.me && ev.para === TARGET));
}

function handleEvent(ev) {
  if (!relevant(ev)) return;
  if (ev.typing) {
    state.typing = nameOf(ev.de);
    render();
    setTimeout(() => { state.typing = ''; render(); }, 4000);
    return;
  }
  state.msgs.push({ dir: 'in', de: ev.de, texto: ev.texto, ts: Date.now() });
  if (state.msgs.length > 500) state.msgs = state.msgs.slice(-500);
  render();
  if (document.hidden && 'Notification' in window && Notification.permission === 'granted') {
    try { new Notification(state.title, { body: ev.texto }); } catch (e) {}
  }
}

async function loadState() {
  try {
    const st = await api('/api/state');
    state.me = st.my_ip;
    state.contacts = st.contacts || [];
    if (!IS_GROUP) {
      const c = state.contacts.find((c) => c.ip === TARGET);
      state.title = c && c.name ? c.name : shortIP(TARGET);
      state.online = !!(c && c.online);
    } else {
      state.title = TARGET;
    }
    render();
  } catch (e) { console.error('state', e); }
}

async function loadHistory() {
  try {
    const entries = await api('/api/history?with=' + encodeURIComponent(HISTORY_WITH) + '&n=100');
    state.msgs = entries.map((h) => ({ dir: h.dir, de: h.de, texto: h.texto, ts: h.ts }));
    render();
  } catch (e) { console.error('history', e); }
}

function connectEvents() {
  const es = new EventSource('/api/events');
  es.onmessage = (e) => {
    try { handleEvent(JSON.parse(e.data)); } catch (err) { console.error('event', err); }
  };
}

let lastTyping = 0;
function maybeTyping() {
  if (IS_GROUP) return;
  const now = Date.now();
  if (now - lastTyping < 3000) return;
  lastTyping = now;
  post('/api/typing', { to: TARGET }).catch(() => {});
}

async function send() {
  const input = $('#input');
  const text = input.value.trim();
  if (!text) return;
  const body = IS_GROUP ? { group: TARGET, text } : { to: TARGET, text };
  try {
    await post('/api/send', body);
    state.msgs.push({ dir: 'out', de: state.me, texto: text, ts: Date.now() });
    input.value = '';
    render();
  } catch (e) {
    alert('falha ao enviar: ' + e.message);
  }
}

function closeChat() {
  // fecha a janela de verdade: o shell GTK remove o pane no destroy;
  // o POST /api/ui/close cobre o caso de a página rodar no navegador
  post('/api/ui/close', { with: WITH }).catch(() => {});
  window.close();
}

$('#send').onclick = send;
$('#btn-close').onclick = closeChat;
$('#input').addEventListener('input', maybeTyping);
$('#input').addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault();
    send();
  }
});

loadState();
loadHistory();
connectEvents();
setInterval(loadState, 5000);
