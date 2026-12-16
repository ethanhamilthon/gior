package tui

import (
	"bufio"
	"fmt"
	"github.com/ethanhamilthon/gior/giorclient/client"
	"golang.org/x/sys/unix"
	"golang.org/x/term"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

type key struct {
	name, text          string
	reportRow, mouseRow int
	Paste               bool
}

var controls = map[rune]string{1: "home", 3: "ctrl+c", 4: "ctrl+d", 5: "end", 8: "backspace", 9: "tab", 10: "alt+enter", 11: "ctrl+k", 13: "enter", 14: "ctrl+n", 16: "ctrl+p", 21: "ctrl+u", 22: "ctrl+v", 23: "ctrl+w", 127: "backspace"}
var sequences = map[string]string{"A": "up", "B": "down", "C": "right", "D": "left", "H": "home", "F": "end", "3~": "delete", "13;2u": "shift+enter", "27;2;13~": "shift+enter", "13;2~": "shift+enter", "13;3u": "alt+enter", "13u": "enter"}

func nextKey(r *bufio.Reader) (key, error) {
	c, _, err := r.ReadRune()
	if err != nil {
		return key{}, err
	}
	if name := controls[c]; name != "" {
		return key{name: name}, nil
	}
	if c != 27 {
		return key{name: string(c), text: string(c)}, nil
	}
	if r.Buffered() == 0 {
		fds := []unix.PollFd{{Fd: int32(os.Stdin.Fd()), Events: unix.POLLIN}}
		if n, _ := unix.Poll(fds, 40); n <= 0 {
			return key{name: "esc"}, nil
		}
	}
	b, err := r.ReadByte()
	if err != nil {
		return key{}, err
	}
	if b == '\r' || b == '\n' {
		return key{name: "alt+enter"}, nil
	}
	if b != '[' && b != 'O' {
		r.UnreadByte()
		return key{name: "esc"}, nil
	}
	var seq string
	for {
		b, err = r.ReadByte()
		if err != nil {
			return key{}, err
		}
		seq += string(b)
		if b >= 0x40 || len(seq) > 32 {
			break
		}
	}
	if strings.HasSuffix(seq, "R") {
		var row, col int
		if n, err := fmt.Sscanf(seq, "%d;%dR", &row, &col); n == 2 && err == nil && row > 0 {
			return key{reportRow: row}, nil
		}
	}
	if strings.HasPrefix(seq, "<") {
		var button, x, y int
		if _, err := fmt.Sscanf(seq, "<%d;%d;%dM", &button, &x, &y); err == nil && y > 0 {
			switch button {
			case 0:
				return key{name: "click", mouseRow: y}, nil
			case 64, 65:
				return key{name: []string{"up", "down"}[button-64], mouseRow: y}, nil
			}
		}
		return key{name: "mouse"}, nil
	}
	if seq == "27u" {
		return key{name: "esc"}, nil
	}
	// CSI-u: Ctrl or Super with Latin V or Cyrillic em. Some terminals
	// include alternate key codes after a colon in the first field.
	if code, mods, ok := strings.Cut(seq, ";"); ok && (mods == "5u" || mods == "9u") {
		primary, _, _ := strings.Cut(code, ":")
		switch primary {
		case "118", "1084", "86", "1052":
			return key{name: "ctrl+v"}, nil
		}
	}
	if strings.HasSuffix(seq, ";5u") {
		var n int
		if _, err := fmt.Sscanf(seq, "%d;5u", &n); err == nil && n >= 'a' && n <= 'z' {
			return key{name: controls[rune(n-'a'+1)]}, nil
		}
	}
	if seq != "200~" {
		return key{name: sequences[seq]}, nil
	}
	var paste strings.Builder
	const end = "\x1b[201~"
	for {
		s, err := r.ReadString('~')
		if err != nil {
			return key{}, err
		}
		paste.WriteString(s)
		if strings.HasSuffix(paste.String(), end) {
			return key{text: strings.TrimSuffix(paste.String(), end), Paste: true}, nil
		}
	}
}
func (m *ui) size() {
	if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 && h > 0 {
		m.width, m.height = w, h
	}
}
func (m *ui) run() error {
	fd := int(os.Stdin.Fd())
	out := os.Stdout
	if !term.IsTerminal(fd) || !term.IsTerminal(int(out.Fd())) {
		return fmt.Errorf("interactive mode requires a terminal; use -rpc for pipes")
	}
	state, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	defer term.Restore(fd, state)
	fmt.Fprint(out, "\x1b[>1u\x1b[?2004h\x1b[6 q")
	const mouseOff = "\x1b[?1000l\x1b[?1006l"
	mouse := false
	defer func() { fmt.Fprint(out, mouseOff, m.clearPrompt(), "\x1b[<u\x1b[0 q\x1b[?2004l") }()
	resize := make(chan os.Signal, 1)
	signal.Notify(resize, syscall.SIGWINCH)
	defer signal.Stop(resize)
	m.size()
	messages := make(chan any)
	done := make(chan struct{})
	defer close(done)
	send := func(v any) {
		select {
		case messages <- v:
		case <-done:
		}
	}
	reports := make(chan int, 1)
	go func() {
		r := bufio.NewReader(os.Stdin)
		for {
			k, err := nextKey(r)
			if err != nil {
				send(err)
				return
			}
			if k.reportRow > 0 {
				select {
				case reports <- k.reportRow:
				default:
				}
				continue
			}
			send(k)
		}
	}()
	// Anchor the first transcript row to the shell, even in a half-empty terminal.
	var screen display
	defer func() {
		if pending := m.flush(); pending != "" {
			fmt.Fprint(out, screen.draw(m, pending))
		}
	}()
	fmt.Fprint(out, "\x1b[6n")
	select {
	case screen.bottom = <-reports:
	case <-time.After(100 * time.Millisecond):
	}
	var ticks <-chan time.Time
	ticker := time.NewTicker(frameInterval)
	ticker.Stop()
	defer ticker.Stop()
	type ready struct {
		a   *client.Client
		err error
	}
	startup := make(chan ready)
	go func() {
		a, err := client.Open(m.ctx, m.options)
		select {
		case startup <- ready{a, err}:
		case <-m.ctx.Done():
			if a != nil {
				a.Close()
			}
		}
	}()
	text := ""
	for {
		cancelled := m.nextRequest()

		if m.busy && ticks == nil {
			ticker.Reset(frameInterval)
			ticks = ticker.C
		} else if !m.busy && ticks != nil {
			ticker.Stop()
			ticks = nil
		}
		frame := screen.draw(m, text)
		if enabled := m.pick != nil || m.pin.scrollable(); enabled != mouse {
			mouse = enabled
			if mouse {
				frame += "\x1b[?1006h\x1b[?1000h"
			} else {
				frame += mouseOff
			}
		}
		text = ""
		if frame != "" {
			if _, err := io.WriteString(out, frame); err != nil {
				return err
			}
		}

	wait:
		select {
		case <-m.ctx.Done():
			return nil
		case result := <-startup:
			if result.err != nil {
				return result.err
			}
			m.a = result.a
			if err := m.start(m.options); err != nil {
				return err
			}
			m.trustPicker()
			text = m.initial
		case <-cancelled:
			m.respondWith(nil)
		case q := <-m.requests:
			text = m.receive(q)
		case <-ticks:
		case <-resize:
			m.size()
		case e, ok := <-m.events:
			if !ok {
				m.events = nil
				continue
			}
			var redraw bool
			text, redraw = m.eventFrame(e)
			if !redraw {
				goto wait
			}
		case msg := <-messages:
			if err, ok := msg.(error); ok {
				return err
			}
			if k, ok := msg.(key); ok {
				if k.name == "mouse" {
					continue
				}
				if k.name == "click" {
					p := m.pick
					if p == nil || k.mouseRow < p.firstRow || k.mouseRow >= p.firstRow+p.visible {
						continue
					}
					p.index = p.firstIndex + k.mouseRow - p.firstRow
					msg = key{name: "enter"}
				}
			}
			switch v := m.update(msg).(type) {
			case quit:
				fmt.Fprint(out, screen.draw(m, m.flush()+m.message(m.palette().notice("quit, session id:", m.a.Info().ID))))
				return nil
			case string:
				if v != "" {
					text = m.message(v)
				}
			case func() any:
				go func() { send(v()) }()
			}
		}
	}
}
