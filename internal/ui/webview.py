#!/usr/bin/env python3
# Janela webview do stahc: GTK3 + WebKit2 carregando a UI local do nó.
# O Go sobe o servidor HTTP e passa a URL por argv; fechar a janela
# encerra só a webview — o nó segue headless.
import sys

import gi

gi.require_version("Gtk", "3.0")
gi.require_version("WebKit2", "4.1")
from gi.repository import Gtk, WebKit2  # noqa: E402

url = sys.argv[1]

win = Gtk.Window(title="stahc Messenger")
win.set_default_size(1100, 720)
win.set_position(Gtk.WindowPosition.CENTER)

web = WebKit2.WebView()
win.add(web)
web.load_uri(url)

win.connect("destroy", Gtk.main_quit)
win.show_all()
Gtk.main()
