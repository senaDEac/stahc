//go:build fyneui

package ui

import (
	"fmt"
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
// execução. Bloqueia até a janela fechar — os comandos rodam em
// goroutine, então fechar a janela apenas desanexa a UI; o nó
// continua no ar até Ctrl+C.
//
// A UI mostra apelidos em vez de ip_fixo sempre que possível — menos
// informação técnica exposta na tela.
func RunChat(srv *mesh.Server, myIP string) {
	a := app.New()
	w := a.NewWindow("stahc")
	w.Resize(fyne.NewSize(760, 500))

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

	srv.SetChatHook(func(ev mesh.ChatEvent) {
		if ev.Grupo != "" {
			appendMsg(fmt.Sprintf("[%s][%s] %s", ev.Grupo, nomeDe(ev.De), ev.Texto))
		} else {
			appendMsg(fmt.Sprintf("[%s] %s", nomeDe(ev.De), ev.Texto))
		}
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
				mu.Unlock()
				contactList.Refresh()
			})
		}
	}()

	entry := widget.NewMultiLineEntry()
	entry.SetMinRowsVisible(4)
	entry.Wrapping = fyne.TextWrapWord
	entry.SetPlaceHolder("mensagem — /g <grupo> <texto> para grupo")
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

	bottom := container.NewVBox(entry,
		container.NewHBox(layout.NewSpacer(), widget.NewButton("Enviar", send)))
	right := container.NewBorder(nil, bottom, nil, nil, chatList)
	split := container.NewHSplit(container.NewBorder(nil, nil, nil, nil, contactList), right)
	split.Offset = 0.22
	w.SetContent(split)
	w.ShowAndRun()
}
