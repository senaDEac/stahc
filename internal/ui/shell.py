#!/usr/bin/env python3
# Shell de janelas do stahc: GTK3 + WebKit2. Sincroniza as janelas com
# GET <api>/api/ui/panes a cada ~400ms — uma janela por pane (contatos
# + um chat por conversa). Fechar uma janela avisa POST /api/ui/closed.
# O processo é do usuário da sessão; o nó segue headless se ele morrer.
import json
import sys
import urllib.request

import gi

gi.require_version("Gtk", "3.0")
gi.require_version("WebKit2", "4.1")
from gi.repository import GLib, Gtk, WebKit2  # noqa: E402

api = sys.argv[1].rstrip("/")
wins = {}   # id -> Gtk.Window
order = 0   # cascata de posição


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


def on_destroy(pid):
    def _h(_w):
        wins.pop(pid, None)
        try:
            http("/api/ui/closed", {"id": pid})
        except Exception:
            pass
        if not wins:
            Gtk.main_quit()
    return _h


def create(pid, pane):
    global order
    win = Gtk.Window(title=pane.get("title") or "stahc")
    win.set_default_size(920, 640)
    off = (order % 6) * 28
    win.move(80 + off, 60 + off)
    order += 1
    web = WebKit2.WebView()
    win.add(web)
    url = pane.get("url", "")
    if url:
        web.load_uri(url)
    win.connect("destroy", on_destroy(pid))
    wins[pid] = win
    win.show_all()


fails = 0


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
            try:
                create(pid, pane)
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
sync()
Gtk.main()
