const $ = (s) => document.querySelector(s);

// Chat de uma conversa só: ?with=<ip> (DM) ou ?with=grupo:<nome>.
const params = new URLSearchParams(location.search);
const WITH = params.get('with') || '';
const IS_GROUP = WITH.startsWith('grupo:');
const TARGET = IS_GROUP ? WITH.slice(6) : WITH;
const HISTORY_WITH = IS_GROUP ? 'grupo:' + TARGET : TARGET;

const ICONS = '/assets/imgs/icons/';
const state = { me: null, contacts: [], title: '', msgs: [], typing: '', lastIn: 0 };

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
const fmtDate = (ts) =>
  new Date(ts).toLocaleString('pt-BR', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' });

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

function nameOf(ip) {
  const c = state.contacts.find((c) => c.ip === ip);
  return c && c.name ? c.name : shortIP(ip);
}

function msgText(m) {
  // escape + emoticon :) como no mock
  return esc(m.texto).replace(/:\)/g,
    `<img class="inline-emoticon" src="${ICONS}emoticon.svg" alt=":)">`);
}

function msgHTML(m) {
  const mine = m.dir === 'out';
  const who = mine ? 'eu' : (IS_GROUP ? nameOf(m.de) : state.title);
  const bubble = mine ? 'bubble-bruno' : 'bubble-ana';
  const sender = mine ? 'right' : '';
  return `<div class="msg-block">
    <div class="msg-sender ${sender}">${esc(who)} (${esc(fmtTime(m.ts))})</div>
    <div class="${bubble}">${msgText(m)}</div>
  </div>`;
}

function render() {
  $('#conv-name').textContent = state.title || shortIP(TARGET);
  $('#conv-sub').textContent = IS_GROUP ?
    `grupo ${TARGET}` : ` <${shortIP(TARGET)}>`;
  $('#messages').innerHTML =
    `<div class="security-note">
      <img src="${ICONS}security.svg" alt="">
      <span>Never give out your password or credit card number in an instant message conversation.</span>
    </div>` +
    state.msgs.map(msgHTML).join('');
  $('#typing').textContent = state.typing ? state.typing + ' digitando…' : '';
  $('#conv-footer').textContent = state.lastIn ?
    `Last message received on ${fmtDate(state.lastIn)}.` :
    'Aguardando mensagens…';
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
  state.lastIn = Date.now();
  if (state.msgs.length > 500) state.msgs = state.msgs.slice(-500);
  render();
  if (document.hidden ||
      (typeof document.hasFocus === 'function' && !document.hasFocus())) {
    alertMsg(ev.texto);
  }
}

// avisa quando a janela do chat está aberta mas desfocada/minimizada:
// Notification nativa se houver, senão o servidor envia notify-send
// (mesmo caminho do aviso automático, com dedup por conversa).
function alertMsg(text) {
  const title = state.title || shortIP(TARGET);
  if ('Notification' in window && Notification.permission === 'granted') {
    try { new Notification(title, { body: text }); return; } catch (e) {}
  }
  // passa o ID da conversa para o toast: /message.html?id=WITH
  post('/api/notify', {
    conv: WITH,
    title: 'Nova mensagem',
    body: text,
    toast: '/message.html?id=' + encodeURIComponent(WITH)
  }).catch(() => {});
}

async function loadState() {
  try {
    const st = await api('/api/state');
    state.me = st.my_ip;
    state.contacts = st.contacts || [];
    if (!IS_GROUP) {
      const c = state.contacts.find((c) => c.ip === TARGET);
      state.title = c && c.name ? c.name : shortIP(TARGET);
      const av = $('#avatar-contact');
      if (c && c.avatar) {
        // foto propagada pelo peer (PeerInfo.avatar)
        av.onerror = () => {
          av.onerror = null;
          av.src = (c.online ? ICONS + 'avatar-online.svg' : ICONS + 'avatar-offline.svg');
        };
        av.src = '/api/peer-avatar?ip=' + encodeURIComponent(TARGET);
      } else {
        av.onerror = null;
        av.src = (c && c.online) ?
          ICONS + 'avatar-online.svg' : ICONS + 'avatar-offline.svg';
      }
    } else {
      state.title = TARGET;
      $('#avatar-contact').src = ICONS + 'avatar-group.svg';
    }
    render();
  } catch (e) { console.error('state', e); }
}

async function loadHistory() {
  try {
    const entries = await api('/api/history?with=' + encodeURIComponent(HISTORY_WITH) + '&n=100');
    state.msgs = entries.map((h) => ({ dir: h.dir, de: h.de, texto: h.texto, ts: h.ts }));
    const last = [...entries].reverse().find((h) => h.dir === 'in');
    if (last) state.lastIn = last.ts;
    render();
  } catch (e) { console.error('history', e); }
}

function connectEvents() {
  // conv=<WITH> registra esta página como apta a avisar desta
  // conversa (o servidor só notifica quando ninguém está apto)
  const es = new EventSource('/api/events?conv=' + encodeURIComponent(WITH));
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
    input.focus();
  } catch (e) {
    alert('falha ao enviar: ' + e.message);
  }
}

function closeChat() {
  post('/api/ui/close', { with: WITH }).catch(() => {});
  window.close();
}

$('#send').onclick = send;
const btnClose = $('#btn-close');
if (btnClose) btnClose.onclick = closeChat;
$('#insertEmoticonBtn').onclick = () => {
  const i = $('#input');
  i.value += ' :)';
  i.focus();
};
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
