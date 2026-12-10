//go:build fyneui

package ui

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"stahc/internal/mesh"
)

// contactIP extrai o ip_fixo de uma entrada "alias|ip" ou "ip".
func contactIP(entry string) string {
	if i := strings.LastIndex(entry, "|"); i >= 0 {
		return entry[i+1:]
	}
	return entry
}

// contactName extrai o apelido ("" se não houver).
func contactName(entry string) string {
	if i := strings.LastIndex(entry, "|"); i >= 0 {
		return entry[:i]
	}
	return ""
}

// displayIP encurta um ip_fixo para exibição ("fd00:57ac::2" → "::2").
func displayIP(ip string) string {
	if i := strings.LastIndex(ip, "::"); i >= 0 {
		return ip[i:]
	}
	return ip
}

// conv é uma conversa: 1:1 por ip_fixo ou grupo ("g:nome").
type conv struct {
	key   string
	grupo string // "" = 1:1
	ip    string // ip_fixo do contato (1:1)
}

func convKeyGrupo(grupo string) string { return "g:" + grupo }

// chatWin é uma janela de conversa aberta.
type chatWin struct {
	win    fyne.Window
	c      conv
	msgs   []string
	list   *widget.List
	typing *widget.Label
	entry  *widget.Entry
	mu     sync.Mutex
}

// appendMsg adiciona linha na lista da janela.
func (cw *chatWin) appendMsg(s string) {
	fyne.Do(func() {
		cw.mu.Lock()
		cw.msgs = append(cw.msgs, s)
		cw.mu.Unlock()
		cw.list.Refresh()
		cw.list.ScrollToBottom()
	})
}

// RunChat abre a janela principal estilo MSN: lista de contatos à
// esquerda e cada conversa abre janela própria. O nó continua
// headless se a janela fechar.
func RunChat(srv *mesh.Server, myIP string) {
	a := app.New()
	a.Metadata().Migrations["fyneDo"] = true // modelo de threads 2.6+: sem warnings
	w := a.NewWindow("stahc Messenger")
	w.Resize(fyne.NewSize(780, 560))

	var mu sync.Mutex
	var contacts []string
	var grupos []string
	unread := map[string]int{}
	wins := map[string]*chatWin{}
	var mainList *widget.List

	nomeDe := func(ip string) string {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range contacts {
			if contactIP(c) == ip {
				if n := contactName(c); n != "" {
					return n
				}
			}
		}
		return displayIP(ip)
	}

	// fmtHist formata uma entrada de histórico para exibição.
	fmtHist := func(h mesh.HistEntry) string {
		when := time.UnixMilli(h.Ts).Format("15:04")
		if strings.HasPrefix(h.Para, "grupo:") {
			return fmt.Sprintf("%s [%s][%s] %s", when,
				strings.TrimPrefix(h.Para, "grupo:"), nomeDe(h.De), h.Texto)
		}
		if h.Dir == "out" {
			return fmt.Sprintf("%s [eu→%s] %s", when, nomeDe(h.Para), h.Texto)
		}
		return fmt.Sprintf("%s [%s] %s", when, nomeDe(h.De), h.Texto)
	}

	tituloConv := func(c conv) string {
		if c.grupo != "" {
			return c.grupo
		}
		return nomeDe(c.ip)
	}

	// openConv abre (ou foca) a janela de uma conversa.
	openConv := func(c conv) {
		fyne.Do(func() {
			mu.Lock()
			if cw, ok := wins[c.key]; ok {
				mu.Unlock()
				cw.win.Show()
				cw.win.RequestFocus()
				return
			}
			mu.Unlock()

			cw := &chatWin{c: c}
			with := c.ip
			if c.grupo != "" {
				with = "grupo:" + c.grupo
			}
			for _, h := range srv.History(with, 100) {
				cw.msgs = append(cw.msgs, fmtHist(h))
			}
			cw.list = widget.NewList(
				func() int { cw.mu.Lock(); defer cw.mu.Unlock(); return len(cw.msgs) },
				func() fyne.CanvasObject { return widget.NewLabel("") },
				func(i widget.ListItemID, o fyne.CanvasObject) {
					cw.mu.Lock()
					defer cw.mu.Unlock()
					if i >= 0 && i < len(cw.msgs) {
						o.(*widget.Label).SetText(cw.msgs[i])
					}
				},
			)
			cw.typing = widget.NewLabel("")
			cw.typing.Hide()
			cw.entry = widget.NewMultiLineEntry()
			cw.entry.SetMinRowsVisible(3)
			cw.entry.Wrapping = fyne.TextWrapWord
			cw.entry.SetPlaceHolder("mensagem…")

			status := widget.NewLabel("")
			if c.grupo == "" {
				go func() {
					for range time.Tick(5 * time.Second) {
						fyne.Do(func() {
							if srv.Online(c.ip, 45*time.Second) {
								status.SetText("Online")
							} else {
								status.SetText("Offline")
							}
						})
					}
				}()
			}

			var lastTyping time.Time
			cw.entry.OnChanged = func(s string) {
				if c.grupo != "" || strings.TrimSpace(s) == "" {
					return
				}
				if time.Since(lastTyping) < 3*time.Second {
					return
				}
				lastTyping = time.Now()
				srv.SendTyping(c.ip)
			}

			send := func() {
				text := strings.TrimSpace(cw.entry.Text)
				if text == "" {
					return
				}
				cw.entry.SetText("")
				var err error
				if c.grupo != "" {
					err = srv.SendGroupTo(c.grupo, text)
				} else {
					err = srv.SendChatTo(c.ip, text)
				}
				if err == nil {
					if c.grupo != "" {
						cw.appendMsg(fmt.Sprintf("[eu→%s] %s", c.grupo, text))
					} else {
						cw.appendMsg(fmt.Sprintf("[eu→%s] %s", nomeDe(c.ip), text))
					}
				}
			}
			cw.entry.OnSubmitted = func(_ string) { send() }

			bottom := container.NewVBox(cw.typing, cw.entry,
				container.NewHBox(layout.NewSpacer(), widget.NewButton("Enviar", send)))
			header := container.NewVBox(
				container.NewHBox(widget.NewLabelWithStyle(tituloConv(c), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), status),
				widget.NewSeparator(),
			)
			cw.win = a.NewWindow(tituloConv(c))
			cw.win.Resize(fyne.NewSize(560, 660))
			cw.win.SetContent(container.NewBorder(header, bottom, nil, nil, cw.list))
			cw.win.SetOnClosed(func() {
				mu.Lock()
				delete(wins, c.key)
				mu.Unlock()
				// List.Select ignora clique no item já selecionado —
				// desselecionar permite reabrir a conversa no próximo clique
				if mainList != nil {
					mainList.UnselectAll()
				}
			})
			mu.Lock()
			wins[c.key] = cw
			mu.Unlock()
			unread[c.key] = 0
			cw.win.Show()
		})
	}

	// setTyping exibe "X digitando..." na janela da conversa (some em 4s).
	setTyping := func(c conv, name string) {
		fyne.Do(func() {
			mu.Lock()
			cw, ok := wins[c.key]
			mu.Unlock()
			if !ok {
				return
			}
			cw.mu.Lock()
			cw.typing.SetText(name + " digitando...")
			cw.typing.Show()
			go func() {
				time.Sleep(4 * time.Second)
				fyne.Do(func() {
					cw.mu.Lock()
					defer cw.mu.Unlock()
					cw.typing.SetText("")
					cw.typing.Hide()
				})
			}()
			cw.mu.Unlock()
		})
	}

	srv.SetChatHook(func(ev mesh.ChatEvent) {
		c := conv{key: ev.De, ip: ev.De}
		if ev.Grupo != "" {
			c = conv{key: convKeyGrupo(ev.Grupo), grupo: ev.Grupo}
		}
		if ev.Typing {
			setTyping(c, nomeDe(ev.De))
			return
		}
		var line string
		if ev.Grupo != "" {
			line = fmt.Sprintf("[%s][%s] %s", ev.Grupo, nomeDe(ev.De), ev.Texto)
		} else {
			line = fmt.Sprintf("[%s] %s", nomeDe(ev.De), ev.Texto)
		}
		mu.Lock()
		cw, ok := wins[c.key]
		if !ok {
			unread[c.key]++
		}
		mu.Unlock()
		if ok {
			cw.appendMsg(line)
		}
		// notificação do SO (Fyne não expõe foco de janela)
		title := nomeDe(ev.De)
		if ev.Grupo != "" {
			title = ev.Grupo + " · " + title
		}
		a.SendNotification(fyne.NewNotification(title, ev.Texto))
	})

	// ---- janela principal: contatos + grupos ----
	// itens: "c:<ip>" contatos, "g:<nome>" grupos
	var itens []string
	refreshMain := func() {
		fyne.Do(func() {
			mu.Lock()
			contacts = srv.Contacts()
			sort.Slice(contacts, func(i, j int) bool {
				ni, nj := contactName(contacts[i]), contactName(contacts[j])
				if ni == "" {
					ni = displayIP(contactIP(contacts[i]))
				}
				if nj == "" {
					nj = displayIP(contactIP(contacts[j]))
				}
				return strings.ToLower(ni) < strings.ToLower(nj)
			})
			grupos = srv.Groups()
			sort.Strings(grupos)
			itens = itens[:0]
			for _, g := range grupos {
				itens = append(itens, "g:"+g)
			}
			for _, c := range contacts {
				itens = append(itens, "c:"+c)
			}
			mu.Unlock()
			mainList.Refresh()
		})
	}

	unreadTag := func(key, name string) string {
		mu.Lock()
		n := unread[key]
		mu.Unlock()
		if n > 0 {
			return fmt.Sprintf("%s (%d)", name, n)
		}
		return name
	}

	dot := func() *canvas.Text { return canvas.NewText("●", theme.Color(theme.ColorNameForeground)) }
	mainList = widget.NewList(
		func() int { mu.Lock(); defer mu.Unlock(); return len(itens) },
		func() fyne.CanvasObject {
			return container.NewHBox(dot(), widget.NewLabel(""))
		},
		func(i widget.ListItemID, o fyne.CanvasObject) {
			if i < 0 || i >= len(itens) {
				return
			}
			mu.Lock()
			it := itens[i]
			mu.Unlock()
			hbox := o.(*fyne.Container)
			d := hbox.Objects[0].(*canvas.Text)
			lbl := hbox.Objects[1].(*widget.Label)
			switch {
			case strings.HasPrefix(it, "g:"):
				g := strings.TrimPrefix(it, "g:")
				d.Text = "◆"
				d.Color = theme.Color(theme.ColorNamePrimary)
				d.Refresh()
				lbl.SetText(unreadTag(convKeyGrupo(g), g))
			default:
				entry := strings.TrimPrefix(it, "c:")
				ip := contactIP(entry)
				name := contactName(entry)
				if name == "" {
					name = displayIP(ip)
				}
				if srv.Online(ip, 45*time.Second) {
					d.Text = "●"
					d.Color = theme.Color(theme.ColorNameSuccess)
				} else {
					d.Text = "○"
					d.Color = theme.Color(theme.ColorNameDisabled)
				}
				d.Refresh()
				lbl.SetText(unreadTag(ip, name))
			}
		},
	)

	// clique abre (ou foca) a conversa — estilo lista de contatos do MSN
	mainList.OnSelected = func(id widget.ListItemID) {
		if id < 0 || id >= len(itens) {
			return
		}
		mu.Lock()
		it := itens[id]
		mu.Unlock()
		var ckey string
		var c conv
		if strings.HasPrefix(it, "g:") {
			g := strings.TrimPrefix(it, "g:")
			ckey = convKeyGrupo(g)
			c = conv{key: ckey, grupo: g}
		} else {
			entry := strings.TrimPrefix(it, "c:")
			ckey = contactIP(entry)
			c = conv{key: ckey, ip: ckey}
		}
		mu.Lock()
		unread[ckey] = 0
		mu.Unlock()
		openConv(c)
		mainList.Refresh()
	}

	// ---- ações ----
	addContactDialog := func() {
		alias := widget.NewEntry()
		alias.SetPlaceHolder("apelido (ex.: Maria)")
		ip := widget.NewEntry()
		ip.SetPlaceHolder("ip_fixo (ex.: fd00:57ac::103)")
		dialog.ShowForm("Adicionar contato", "Adicionar", "Cancelar",
			[]*widget.FormItem{
				{Text: "Apelido", Widget: alias},
				{Text: "IP fixo", Widget: ip},
			}, func(ok bool) {
				if !ok || strings.TrimSpace(ip.Text) == "" {
					return
				}
				entry := strings.TrimSpace(ip.Text)
				if n := strings.TrimSpace(alias.Text); n != "" {
					entry = n + "|" + entry
				}
				srv.AddContactEntry(entry)
				refreshMain()
			}, w)
	}
	joinGroupDialog := func() {
		dialog.ShowEntryDialog("Entrar em grupo", "nome", func(s string) {
			if strings.TrimSpace(s) != "" {
				srv.JoinGroup(strings.TrimSpace(s))
				refreshMain()
			}
		}, w)
	}

	menu := fyne.NewMainMenu(
		fyne.NewMenu("Arquivo", fyne.NewMenuItem("Sair", func() { a.Quit() })),
		fyne.NewMenu("Contatos",
			fyne.NewMenuItem("Adicionar contato…", addContactDialog),
			fyne.NewMenuItem("Entrar em grupo…", joinGroupDialog)),
		fyne.NewMenu("Exibir", fyne.NewMenuItem("Atualizar", refreshMain)),
		fyne.NewMenu("Ajuda", fyne.NewMenuItem("Sobre", func() {
			dialog.ShowInformation("stahc", "chat P2P — WireGuard + Noise XX", w)
		})),
	)
	w.SetMainMenu(menu)

	// toolbar só com ações (clique na lista já abre a conversa)
	toolbar := widget.NewToolbar(
		widget.NewToolbarAction(theme.ContentAddIcon(), addContactDialog),
		widget.NewToolbarAction(theme.MailComposeIcon(), joinGroupDialog),
	)

	header := container.NewVBox(
		widget.NewLabelWithStyle("Contato", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewSeparator(),
	)
	statusBar := widget.NewLabel("")
	go func() {
		for range time.Tick(5 * time.Second) {
			fyne.Do(func() {
				mu.Lock()
				nOn := 0
				for _, c := range contacts {
					if srv.Online(contactIP(c), 45*time.Second) {
						nOn++
					}
				}
				mu.Unlock()
				statusBar.SetText(fmt.Sprintf("%d contatos — %d online", len(contacts), nOn))
			})
		}
	}()

	go func() {
		for range time.Tick(3 * time.Second) {
			refreshMain()
		}
	}()
	refreshMain()

	w.SetContent(container.NewBorder(header, statusBar, nil, nil,
		container.NewVBox(toolbar, mainList)))
	w.ShowAndRun()
}
