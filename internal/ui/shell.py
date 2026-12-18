#!/usr/bin/env python3
# Shell de janelas do stahc: GTK3 + WebKit2. Sincroniza as janelas com
# GET <api>/api/ui/panes a cada ~400ms — uma janela por pane (contatos
# + um chat por conversa). Fechar uma janela avisa POST /api/ui/closed.
# O processo é do usuário da sessão; o nó segue headless se ele morrer.
import json
import os
import sys
import urllib.request

import gi

gi.require_version("Gtk", "3.0")
gi.require_version("Gdk", "3.0")
gi.require_version("WebKit2", "4.1")
from gi.repository import Gdk, GLib, Gtk, WebKit2  # noqa: E402

api = sys.argv[1].rstrip("/")
# compositing desativado (WEBKIT_DISABLE_COMPOSITING_MODE=1 — p.ex. VMs
# sem GPU acelerada, onde o compositor do WebKit falha em silêncio e a
# janela fica 100% transparente): o renderizador não-composited não pinta
# a página sobre fundo com alpha 0, então neste modo mantemos fundo opaco
# (a própria página pinta por cima; o efeito glass/backdrop-filter não
# funciona sem compositing de qualquer forma).
NO_COMP = os.environ.get("WEBKIT_DISABLE_COMPOSITING_MODE") == "1"
wins = {}   # id -> Gtk.Window
order = 0   # cascata de posição

# geometria persistente por janela (mesmo esquema do sfrega:
# ~/.config/<app>/webview.geom — aqui um JSON por pane em
# ~/.config/stahc/shell.geom.json, gravado a cada ~1s quando muda)
state_dir = os.path.join(os.path.expanduser("~"), ".config", "stahc")
geom_path = os.path.join(state_dir, "shell.geom.json")
geom = {}
try:
    os.makedirs(state_dir, exist_ok=True)
    with open(geom_path) as f:
        geom = json.load(f)
except Exception:
    pass
last_geom = {}


def save_geom():
    global last_geom
    cur = {}
    for pid, win in list(wins.items()):
        if pid.startswith("toast:"):
            continue
        try:
            x, y = win.get_position()
            w, h = win.get_size()
        except Exception:
            continue
        if w < 60 or h < 40:
            continue
        cur[pid] = [x, y, w, h]
    if cur == last_geom:
        return True
    last_geom = cur
    # panes fechadas mantêm a última geometria conhecida (reabrem
    # onde estavam); as abertas sobrescrevem a cada tick
    geom.update(cur)
    try:
        with open(geom_path, "w") as f:
            json.dump(geom, f)
    except Exception:
        pass
    return True


def http(path, obj=None):
    data = None
    headers = {}
    if obj is not None:
        data = json.dumps(obj).encode()
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(api + path, data=data, headers=headers)
    with urllib.request.urlopen(req, timeout=5) as r:
        body = r.read().decode()
    return json.loads(body) if body else {}


TOAST_W = 328
TOAST_STEP = 30  # quanto o card "aposenta" sobe — fica congelado aí

# slot de cada toast: 0 = embaixo (card atual, visível inteiro);
# 1 = aposentado (todos ocupam a MESMA posição 30px acima — só o topo
# do mais recente da pilha aparece). Uma vez aposentado, nunca mais
# se mexe; só volta ao slot 0 se for promovido quando o card de baixo
# fecha.
toast_slot = {}


def _toast_area():
    # canto inferior direito da área de trabalho (exclui o painel)
    try:
        scr = Gdk.Screen.get_default()
        wa = scr.get_monitor_workarea(scr.get_primary_monitor())
        return wa.x + wa.width - TOAST_W - 10, wa.y + wa.height
    except Exception:
        return None, None


def place_toast(pid, slot):
    # NÃO usar WindowTypeHint.NOTIFICATION: o muffin (Cinnamon)
    # posiciona janelas desse tipo sozinho e ignora move() — com
    # UTILITY + decorated(False) o cliente controla a posição.
    x, wa_bottom = _toast_area()
    win = wins.get(pid)
    if x is None or win is None:
        return
    try:
        _w, h = win.get_size()
    except Exception:
        h = 118
    if h < 40:
        h = 118
    # slot 0: cola embaixo; slot 1: 30px acima do slot 0
    win.move(x, wa_bottom - h - 10 - (TOAST_STEP if slot else 0))


def toast_bottom_pid():
    for pid in wins:
        if pid.startswith("toast:") and toast_slot.get(pid) == 0:
            return pid
    return None


def on_destroy(pid):
    def _h(_w):
        wins.pop(pid, None)
        toast_slot.pop(pid, None)
        try:
            http("/api/ui/closed", {"id": pid})
        except Exception:
            pass
        if pid.startswith("toast:"):
            # se o card de baixo fechou, o mais recente da pilha
            # aposentada desce para virar o card visível
            old = toast_bottom_pid()
            if old is None:
                for p in reversed(list(wins)):
                    if p.startswith("toast:") and toast_slot.get(p) == 1:
                        toast_slot[p] = 0
                        place_toast(p, 0)
                        try:
                            wins[p].get_window().raise_()
                        except Exception:
                            pass
                        break
        if not wins:
            Gtk.main_quit()
    return _h


# Pisos mínimos fixos por tipo de pane (largura, altura em px).
# "contacts" é uma lista estreita; chats precisam de espaço para a
# conversa. O geom.json continua guardando a última geometria para
# restaurar posição/tamanho — o mínimo NÃO deriva dele.
PANE_MIN = {
    "contacts": (300, 200),
}
PANE_MIN_DEFAULT = (490, 470)


def pane_min_size(pid):
    return PANE_MIN.get(pid, PANE_MIN_DEFAULT)


def create(pid, pane):
    global order
    toast = pid.startswith("toast:")
    win = Gtk.Window(title=pane.get("title") or "stahc")
    if not NO_COMP:
        if vis := win.get_screen().get_rgba_visual():
            win.set_visual(vis)
        win.set_app_paintable(True)
        win.override_background_color(Gtk.StateFlags.NORMAL, Gdk.RGBA(0, 0, 0, 0))
    if toast:
        # banner "acabou de entrar": sem moldura, sem barra de tarefas,
        # acima de tudo e sem roubar foco — ergue-se pouco acima do
        # relógio (canto inferior direito da área de trabalho).
        # UTILITY (não NOTIFICATION): o muffin posiciona janelas
        # NOTIFICATION sozinho e ignora move() do cliente.
        win.set_decorated(False)
        win.set_type_hint(Gdk.WindowTypeHint.UTILITY)
        win.set_keep_above(True)
        win.set_skip_taskbar_hint(True)
        win.set_accept_focus(False)
        win.stick()
        win.set_default_size(328, 118)
    else:
        # Piso fixo por tipo de pane — o geom.json guarda a ÚLTIMA
        # geometria para restaurar posição/tamanho, NÃO para definir o
        # mínimo (antes o piso era o último tamanho salvo e erodia a
        # cada resize/restart).
        minw, minh = pane_min_size(pid)
        _gx, _gy, _gw, _gh = geom.get(pid, [0, 0, 0, 0])
        _dw = _gw if _gw >= minw else minw
        _dh = _gh if _gh >= minh else minh
        win.set_default_size(_dw, _dh)
        win.set_size_request(minw, minh)
    off = (order % 6) * 28
    win.move(80 + off, 60 + off)
    order += 1
    web = WebKit2.WebView()
    if NO_COMP and toast:
        # sem compositing a transparência não pinta: cor de topo do
        # gradiente do toast para os cantos arredondados sumirem
        web.set_background_color(Gdk.RGBA(0.608, 0.784, 0.949, 1))
    elif not NO_COMP:
        web.set_background_color(Gdk.RGBA(0, 0, 0, 0))
    # aceleração forçada: sem ela o WebKit cai em software rendering e
    # backdrop-filter (vidro fosco do CSS) é ignorado
    settings = WebKit2.Settings()
    if NO_COMP:
        settings.set_hardware_acceleration_policy(WebKit2.HardwareAccelerationPolicy.NEVER)
    else:
        settings.set_hardware_acceleration_policy(WebKit2.HardwareAccelerationPolicy.ALWAYS)
    web.set_settings(settings)
    box = Gtk.Box(orientation=Gtk.Orientation.VERTICAL)
    if toast:
        # toast é 328x118 fixo — o size_request(200,200) dos panes
        # normais esticaria a janela para 200 de altura
        web.set_size_request(310, 105)
        box.set_size_request(310, 105)
    else:
        web.set_size_request(200, 200)
        box.set_size_request(200, 200)
    box.pack_start(web, True, True, 0)
    win.add(box)
    url = pane.get("url", "")
    if url.startswith("/"):
        # pane com URL relativa (toast): resolve contra a API local
        url = api + url
    if url:
        web.load_uri(url)
    win.connect("destroy", on_destroy(pid))
    if pid == "contacts":
        win.connect("delete-event", on_delete_contacts)
    wins[pid] = win
    if toast:
        # quem estava embaixo aposenta: sobe 30px UMA vez e congela.
        # O novo assume o slot 0 (embaixo, visível inteiro). A ordem
        # de criação já dá o z-order certo: o novo fica no topo e o
        # recém-aposentado acima dos mais antigos da pilha.
        old = toast_bottom_pid()
        if old is not None and old != pid:
            toast_slot[old] = 1
            place_toast(old, 1)
        toast_slot[pid] = 0
        win.show_all()
        place_toast(pid, 0)
        # garante que o card novo fique NA FRENTE da pilha — sem
        # raise explícito o muffin pode deixá-lo atrás dos
        # aposentados (keep_above igual deixa a ordem ambígua)
        try:
            win.get_window().raise_()
        except Exception:
            pass
        return
    # restaura geometria salva desta pane antes de mapear — depois do
    # show_all o WM pode ignorar move/resize programatico (sfrega faz
    # o mesmo: geometria aplicada antes do show)
    try:
        x, y, w, h = geom.get(pid, [])
        if w >= 60 and h >= 40:
            win.move(x, y)
            mw, mh = pane_min_size(pid)
            win.resize(max(w, mw), max(h, mh))
    except Exception:
        pass
    win.show_all()


fails = 0
contacts_suppressed = False
last_focus = {}  # pid -> último "focus" do /api/ui/panes já aplicado


def on_delete_contacts(win, _event):
    # Fechar a janela principal = decisão: sair do app (nó morre,
    # offline p/ todos) ou continuar em segundo plano (nó segue na
    # malha, janela não reabre). Cancelar bloqueia o fechamento.
    global contacts_suppressed
    dlg = Gtk.MessageDialog(
        win,
        Gtk.DialogFlags.MODAL,
        Gtk.MessageType.QUESTION,
        Gtk.ButtonsType.NONE,
        "Sair do stahc?",
    )
    dlg.format_secondary_text(
        "Sair encerra o nó — você fica offline para todos. "
        "Segundo plano mantém o nó ativo sem janela."
    )
    dlg.add_button("Cancelar", Gtk.ResponseType.CANCEL)
    dlg.add_button("Segundo plano", Gtk.ResponseType.NO)
    dlg.add_button("Sair", Gtk.ResponseType.YES)
    resp = dlg.run()
    dlg.destroy()
    if resp == Gtk.ResponseType.YES:
        try:
            http("/api/quit", {})
        except Exception:
            pass
        return False
    if resp == Gtk.ResponseType.NO:
        contacts_suppressed = True
        return False
    return True


def sync():
    global fails
    try:
        panes = http("/api/ui/panes").get("panes", {})
        fails = 0
    except Exception:
        # API fora do ar = nó morreu/reiniciou: o shell é órfão e
        # sai depois de ~8s sem resposta (evita janelas zumbis e
        # shells duplicados competindo pelas mesmas panes)
        fails += 1
        if fails >= 20:
            Gtk.main_quit()
            return False
        return True
    for pid, pane in panes.items():
        if pid not in wins:
            if pid == "contacts" and contacts_suppressed:
                continue
            try:
                create(pid, pane)
            except Exception:
                import traceback
                traceback.print_exc()
        # focus: /api/ui/open incrementa o contador — cada clique em
        # contato/chat traz a janela ao topo (vale p/ janela nova e
        # para uma já aberta atrás das outras)
        win = wins.get(pid)
        f = pane.get("focus") or 0
        if win is not None and f and f != last_focus.get(pid):
            last_focus[pid] = f
            try:
                win.present()
            except Exception:
                pass
    for pid in list(wins):
        if pid not in panes:
            try:
                wins.pop(pid).destroy()
            except Exception:
                pass
    return True


GLib.timeout_add(400, sync)
GLib.timeout_add(1000, save_geom)
sync()
Gtk.main()
