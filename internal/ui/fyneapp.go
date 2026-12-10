package ui

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"stahc/internal/mesh"
	"stahc/internal/protocol/pb"
)

// RunChat abre a janela Fyne de chat acoplada a um mesh.Server em
// execução. Bloqueia até a janela fechar — o chamador deve rodar
// srv.Serve em goroutine quando usar -ui.
func RunChat(srv *mesh.Server, myIP string) {
	a := app.New()
	w := a.NewWindow("stahc — " + myIP)
	w.Resize(fyne.NewSize(760, 500))

	var mu sync.Mutex
	var msgs []string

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
			appendMsg(fmt.Sprintf("[%s][%s] %s", ev.Grupo, ev.De, ev.Texto))
		} else {
			appendMsg(fmt.Sprintf("[%s] %s", ev.De, ev.Texto))
		}
	})
	appendMsg("— stahc " + myIP + " —")

	// peers: lista à esquerda, atualizada a cada 3s
	var peers []*pb.PeerInfo
	selected := -1
	peerList := widget.NewList(
		func() int { return len(peers) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(i widget.ListItemID, o fyne.CanvasObject) {
			if i < 0 || i >= len(peers) {
				return
			}
			p := peers[i]
			on := srv.Online(p.IpFixo, 45*time.Second)
			mark := " "
			if on {
				mark = "●"
			}
			o.(*widget.Label).SetText(fmt.Sprintf("%s %s", mark, p.IpFixo))
		},
	)
	peerList.OnSelected = func(id widget.ListItemID) {
		if id >= 0 && id < len(peers) {
			selected = id
		}
	}
	go func() {
		for range time.Tick(3 * time.Second) {
			fyne.Do(func() {
				peers = srv.Peers()
				peerList.Refresh()
			})
		}
	}()

	entry := widget.NewEntry()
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
		if selected < 0 || selected >= len(peers) {
			appendMsg("— selecione um peer à esquerda —")
			return
		}
		to := peers[selected].IpFixo
		if err := srv.SendChatTo(to, text); err == nil {
			appendMsg(fmt.Sprintf("[eu→%s] %s", to, text))
		}
	}
	entry.OnSubmitted = func(_ string) { send() }

	right := container.NewBorder(nil, container.NewHBox(entry, widget.NewButton("Enviar", send)), nil, nil, chatList)
	split := container.NewHSplit(container.NewBorder(nil, nil, nil, nil, peerList), right)
	split.Offset = 0.22
	w.SetContent(split)
	w.ShowAndRun()
}
