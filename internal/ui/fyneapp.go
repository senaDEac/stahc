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
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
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

// RunChat abre a janela Fyne de chat acoplada a um mesh.Server em
// execução. Os comandos rodam em goroutine — fechar a janela apenas
// desanexa a UI; o nó continua no ar até Ctrl+C.
//
// A UI mostra apelidos em vez de ip_fixo sempre que possível — menos
// informação técnica exposta na tela.
func RunChat(srv *mesh.Server, myIP string) {
	a := app.New()
	w := a.NewWindow("stahc")
	w.Resize(fyne.NewSize(760, 540))

	var mu sync.Mutex
	var msgs []string
	var contacts []string

	// nomeDe resolve ip_fixo → apelido do contato (ou forma curta).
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

	chatList := widget.NewList(
		func() int {
			mu.Lock()
			defer mu.Unlock()
			return len(msgs)
		},
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(i widget.ListItemID, o fyne.CanvasObject) {
			mu.Lock()
			defer mu.Unlock()
			if i >= 0 && i < len(msgs) {
				o.(*widget.Label).SetText(msgs[i])
			}
		},
	)

	appendMsg := func(s string) {
		fyne.Do(func() {
			mu.Lock()
			msgs = append(msgs, s)
			mu.Unlock()
			chatList.Refresh()
			chatList.ScrollToBottom()
		})
	}

	// histórico local (history.jsonl decifrado) — últimas 100
	for _, h := range srv.History("", 100) {
		when := time.UnixMilli(h.Ts).Format("15:04")
		switch {
		case strings.HasPrefix(h.Para, "grupo:"):
			appendMsg(fmt.Sprintf("%s [%s][%s] %s", when, strings.TrimPrefix(h.Para, "grupo:"), nomeDe(h.De), h.Texto))
		case h.Dir == "out":
			appendMsg(fmt.Sprintf("%s [eu→%s] %s", when, nomeDe(h.Para), h.Texto))
		default:
			appendMsg(fmt.Sprintf("%s [%s] %s", when, nomeDe(h.De), h.Texto))
		}
	}
	if len(msgs) > 0 {
		appendMsg("— histórico —")
	}

	// indicador "digitando..." — some sozinho após 4s
	typingLabel := widget.NewLabel("")
	typingLabel.Hide()
	var typingMu sync.Mutex
	var typingUntil time.Time
	setTyping := func(name string, dur time.Duration) {
		fyne.Do(func() {
			typingMu.Lock()
			typingUntil = time.Now().Add(dur)
			typingMu.Unlock()
			typingLabel.SetText(name + " digitando...")
			typingLabel.Show()
		})
	}
	go func() {
		for range time.Tick(time.Second) {
			fyne.Do(func() {
				typingMu.Lock()
				expired := time.Now().After(typingUntil)
				typingMu.Unlock()
				if expired && typingLabel.Text != "" {
					typingLabel.SetText("")
					typingLabel.Hide()
				}
			})
		}
	}()

	srv.SetChatHook(func(ev mesh.ChatEvent) {
		if ev.Typing {
			setTyping(nomeDe(ev.De), 4*time.Second)
			return
		}
		var line string
		if ev.Grupo != "" {
			line = fmt.Sprintf("[%s][%s] %s", ev.Grupo, nomeDe(ev.De), ev.Texto)
		} else {
			line = fmt.Sprintf("[%s] %s", nomeDe(ev.De), ev.Texto)
		}
		appendMsg(line)
		// notificação do SO — Fyne não expõe foco de janela, então
		// notificamos sempre; o DE decide se destaca ou não
		title := nomeDe(ev.De)
		if ev.Grupo != "" {
			title = ev.Grupo + " · " + title
		}
		a.SendNotification(fyne.NewNotification(title, ev.Texto))
	})
	appendMsg("— stahc —")

	// contatos: lista à esquerda (modelo MSN — só quem você conhece),
	// atualizada a cada 3s
	selected := ""
	contactList := widget.NewList(
		func() int {
			mu.Lock()
			defer mu.Unlock()
			return len(contacts)
		},
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(i widget.ListItemID, o fyne.CanvasObject) {
			if i < 0 || i >= len(contacts) {
				return
			}
			mu.Lock()
			c := contacts[i]
			mu.Unlock()
			ip := contactIP(c)
			mark := " "
			if srv.Online(ip, 45*time.Second) {
				mark = "●"
			}
			label := contactName(c)
			if label == "" {
				label = displayIP(ip)
			}
			o.(*widget.Label).SetText(fmt.Sprintf("%s %s", mark, label))
		},
	)
	contactList.OnSelected = func(id widget.ListItemID) {
		if id >= 0 && id < len(contacts) {
			selected = contactIP(contacts[id])
		}
	}
	go func() {
		for range time.Tick(3 * time.Second) {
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
				mu.Unlock()
				contactList.Refresh()
			})
		}
	}()

	entry := widget.NewMultiLineEntry()
	entry.SetMinRowsVisible(4)
	entry.Wrapping = fyne.TextWrapWord
	entry.SetPlaceHolder("mensagem — /g <grupo> <texto> para grupo")

	// "digitando..." de saída: throttle 3s enquanto houver texto
	var lastTyping time.Time
	entry.OnChanged = func(s string) {
		if selected == "" || strings.TrimSpace(s) == "" {
			return
		}
		if time.Since(lastTyping) < 3*time.Second {
			return
		}
		lastTyping = time.Now()
		srv.SendTyping(selected)
	}

	send := func() {
		text := strings.TrimSpace(entry.Text)
		if text == "" {
			return
		}
		entry.SetText("")
		if strings.HasPrefix(text, "/g ") {
			rest := strings.TrimPrefix(text, "/g ")
			grp, msg, _ := strings.Cut(rest, " ")
			if grp != "" && msg != "" {
				if err := srv.SendGroupTo(grp, msg); err == nil {
					appendMsg(fmt.Sprintf("[eu→%s] %s", grp, msg))
				}
			}
			return
		}
		if selected == "" {
			appendMsg("— selecione um contato à esquerda —")
			return
		}
		to := selected
		if err := srv.SendChatTo(to, text); err == nil {
			appendMsg(fmt.Sprintf("[eu→%s] %s", nomeDe(to), text))
		}
	}
	entry.OnSubmitted = func(_ string) { send() }

	bottom := container.NewVBox(typingLabel, entry,
		container.NewHBox(layout.NewSpacer(), widget.NewButton("Enviar", send)))
	right := container.NewBorder(nil, bottom, nil, nil, chatList)
	split := container.NewHSplit(container.NewBorder(nil, nil, nil, nil, contactList), right)
	split.Offset = 0.22
	w.SetContent(split)
	w.ShowAndRun()
}
