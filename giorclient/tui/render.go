package tui

import (
	"fmt"
	"github.com/charmbracelet/x/ansi"
	g "github.com/ethanhamilthon/gior/giorlib"
	"strconv"
	"strings"
	"time"
)

func (m *ui) eventFrame(e g.Event) (string, bool) {
	// Buffered text only needs a frame when the status changes to writing.
	writing := (m.live.Len() > 0 || m.provisional.Len() > 0) && len(m.reasoning) == 0
	operation := m.writingAfter
	text := m.event(e)
	switch e.Kind {
	case "reasoning.delta":
		return text, false // Preview updates ride the activity ticker.
	case "text.delta":
		return text, text != "" || !writing || operation != m.writingAfter
	}
	return text, true
}

func (m *ui) event(e g.Event) string {
	if e.Kind == "input.accepted" || e.Kind == "input.rejected" {
		if m.awaitingFirst {
			m.awaitingFirst = false
		} else if m.steering != "" && e.Text == m.steering {
			if e.Kind == "input.accepted" && (m.input.Value() == m.steering || strings.TrimSpace(m.input.Value()) == m.steering) {
				m.input.Reset()
			}
			m.steering = ""
		}
	}
	switch e.Kind {
	case "tool.streaming":
		m.streamingLua = true
	case "step.started", "stream.reset", "tool.started", "step.finished", "turn.finished", "error":
		m.streamingLua = false
	}
	switch e.Kind {
	case "stream.reset":
		m.markdown = markdownBuffer{}
		m.provisional.Reset()
		m.reasoning = nil
	case "stream.retry":
		return m.message(system("Reconnecting... " + flat(e.Text)))
	case "step.started":
		m.streaming = true
		m.provisional.Reset()
		m.reasoning = nil
	case "step.finished":
		m.stepUsage = e.Usage
		m.reasoning = nil
		return m.flush()
	case "reasoning.delta":
		// Retain a short tail for resizing, not the full stream.
		const limit = 4096
		for _, ch := range e.Text {
			if len(m.reasoning) == limit {
				m.reasoning = m.reasoning[:copy(m.reasoning, m.reasoning[limit/2:])]
			}
			m.reasoning = append(m.reasoning, ch)
		}
	case "turn.started":
		m.reasoning = nil
		m.reportedError = false
		m.busy = true
		m.started = time.Now()
		m.live.Reset()
	case "text.delta":
		if m.streaming {
			m.provisional.WriteString(e.Text)
		} else {
			m.live.WriteString(e.Text)
		}
		if e.Text != "" {
			m.reasoning = nil
			m.writingAfter = m.tracker.snapshot().operation
		}
		return m.reply(e.Text, false)
	case "tool.started":
		m.reasoning = nil
		return m.flush()
	case "input.accepted":
		m.repaintInput = true
		if e.Text == "" && m.tracker.takeImage() != "" {
			// Image-only input has nothing to show as a user message.
			return m.flush()
		}
		return m.flush() + m.message(m.userBlock(e.Text))
	case "input.rejected":
		if e.Text == "" {
			if m.tracker.takeImage() != "" {
				return m.flush() + m.message(system("Not sent: image"))
			}
		}
		return m.flush() + m.message(system("Not sent: "+flat(e.Text)))
	case "error":
		m.reasoning = nil
		m.reportedError = true
		return m.flush() + m.message(system("error: "+flat(e.Text)))
	case "warning", "activity", "notice":
		return m.message(system(flat(e.Text)))
	case "turn.finished":
		m.reasoning = nil
		m.stepUsage = nil
		m.busy = false
		if m.a != nil {
			m.a.Refresh(m.ctx)
		}
		started := m.started
		m.started = time.Time{}
		if m.live.Len() > 0 {
			m.last = m.live.String()
			m.live.Reset()
		}
		out := m.flush()
		if e.Text != "completed" {
			if e.Text != "failed" || !m.reportedError {
				out += m.message(system(flat(e.Text)))
			}
			m.reportedError = false
		} else if !started.IsZero() {
			out += m.message(timer("✓", time.Since(started)) + m.tracker.snapshot().changes())
		}
		if m.pending != (g.Settings{}) {
			settings := m.pending
			m.pending = g.Settings{}
			if err := m.a.Change(m.ctx, settings); err != nil {
				out += m.message(system("error: " + flat(err.Error())))
			}
		}
		return out
	}
	return ""
}
func (m *ui) separator() string {
	if m.hasMessage {
		return "\n"
	}
	m.hasMessage = true
	return ""
}
func (m *ui) message(s string) string {
	s = strings.Trim(s, "\n")
	if s == "" {
		return ""
	}
	return m.separator() + s + "\n"
}

func (m *ui) reply(delta string, final bool) string {
	s, same := m.markdown.fragments(delta, m.width, final)
	if same && s != "" {
		return s + "\n"
	}
	return m.message(s)
}
func (m *ui) flush() string {
	// Commit only successful attempts to the copyable reply.
	m.streaming = false
	m.live.WriteString(m.provisional.String())
	m.provisional.Reset()
	return m.reply("", true)
}
func flat(s string) string    { return strings.Join(strings.Fields(clean(s)), " ") }
func inline(s string) string  { return strings.NewReplacer("\n", "↵", "\t", " ").Replace(s) }
func (m *ui) inputWidth() int { return max(1, m.width-3) }

func usageValue(n int) string {
	if n == 0 {
		return "—"
	}
	if n < 1000 {
		return strconv.Itoa(n)
	}
	unit, suffix := 1000, "K"
	if n >= 999_950_000 {
		unit, suffix = 1_000_000_000, "B"
	} else if n >= 999_950 {
		unit, suffix = 1_000_000, "M"
	}
	tenths := n / (unit / 10)
	if n%(unit/10) >= unit/20 {
		tenths++
	}
	return fmt.Sprintf("%d,%d%s", tenths/10, tenths%10, suffix)
}
func cachePercent(cached, base int) string {
	if base <= 0 {
		return "—"
	}
	return strconv.Itoa(100*cached/base) + "%"
}
func spaces(n int) string { return strings.Repeat(" ", max(0, n)) }

const (
	accent        = "\x1b[38;2;196;181;253m"
	muted         = "\x1b[38;2;125;125;125m"
	frameInterval = 100 * time.Millisecond
)

func activity(elapsed time.Duration) string {
	frames := [...]string{"·", "✢", "✳", "✶", "✻", "✽", "✻", "✶", "✳", "✢"}
	return timer(frames[elapsed/frameInterval%time.Duration(len(frames))], elapsed)
}
func timer(symbol string, elapsed time.Duration) string {
	return fmt.Sprintf("%s%s \x1b[1m%d sec%s", accent, symbol, elapsed/time.Second, reset)
}
func footer(info g.Info, w int) string {
	model := flat(info.Model)
	if model != "" {
		effort := flat(info.Effort)
		if effort == "" {
			effort = "default"
		}
		model += "/" + effort
	}
	u := info.Usage
	cache := cachePercent(u.Cached, u.CacheBase) + "/" + cachePercent(u.LastCached, u.LastCacheBase)
	stats := "↑" + usageValue(u.Input) + " ↓" + usageValue(u.Output) + " C" + cache + " CTX" + usageValue(u.Context)

	if ansi.StringWidth(stats) > w {
		stats = ""
	}
	model = ansi.Truncate(model, max(0, w-ansi.StringWidth(stats)-1), "…")
	return muted + model + spaces(w-ansi.StringWidth(model)-ansi.StringWidth(stats)) + stats + reset
}
func up(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf("\x1b[%dA", n)
}

const reset = "\x1b[0m"

const fieldBG = "\x1b[48;2;32;32;32m"

func field(rows []inputRow, w, pad int) []string {
	blank := fieldBG + spaces(w) + reset
	var lines []string
	if pad > 0 {
		lines = append(lines, blank)
	}
	for _, row := range rows {
		s := ansi.Truncate(" "+row.text, w, "")
		lines = append(lines, fieldBG+s+spaces(w-ansi.StringWidth(s))+reset)
	}
	if pad > 0 {
		lines = append(lines, blank)
	}
	return lines
}
func (m *ui) userBlock(text string) string {
	rows, _, _ := (editor{left: quoteLiteral.Replace(clean(text))}).rows(m.inputWidth())
	return strings.Join(field(rows, max(0, m.width-1), 1), "\n") + "\n"
}
func previewTail(s string, width int) string {
	if width <= 1 {
		return "…"
	}
	if excess := ansi.StringWidth(s) - width; excess > 0 {
		tail := ansi.TruncateLeft(s, excess+1, "…")
		// A wide grapheme can straddle the cut. Drop it, not the newest text.
		if ansi.StringWidth(tail) > width {
			return ansi.TruncateLeft(s, excess+2, "…")
		}
		return tail
	}
	return s
}

type composerCache struct {
	editor          editor
	width, row, col int
	rows            []inputRow
}

func (m *ui) composerRows(e editor) ([]inputRow, int, int) {
	width := m.inputWidth()
	if m.form != nil || m.pick != nil {
		return e.rows(width)
	}
	c := &m.wrapped
	if c.width != width || c.editor != e {
		c.editor, c.width = e, width
		c.rows, c.row, c.col = e.rows(width)
	}
	return c.rows, c.row, c.col
}

func (m *ui) layout() ([]string, int) {
	w := max(0, m.width-1)
	e := m.input
	p := m.pick
	if m.form != nil {
		e = m.form.display()
	} else if p == nil {
		p = m.slash()
	} else if p.command == "@" {
		e.InsertString("@" + inline(p.dir+p.query))
	} else {
		e = editor{left: quoteLiteral.Replace(inline(p.query))}
	}
	rows, i, col := m.composerRows(e)
	h := max(1, m.height-2)
	var lines []string
	if m.busy && !m.started.IsZero() && h >= 3 {
		p := m.tracker.snapshot()
		prefix := activity(time.Since(m.started)) + p.changes() + muted + " · "
		switch preview := flat(string(m.reasoning)); {
		case m.steering != "":
			p.current = "steering..."
		case m.streamingLua:
			p.current = "streaming lua..."
		case preview != "":
			prefix += "reasoning: "
			p.current = "\x1b[3m" + previewTail(preview, w-ansi.StringWidth(prefix))
		case (m.live.Len() > 0 || m.provisional.Len() > 0) && m.writingAfter == p.operation:
			p.current = "writing..."
		case p.current == "":
			p.current = "thinking..."
		}
		status := prefix + p.current
		lines = []string{ansi.Truncate(status, w, "…") + reset, ""}
		h -= len(lines)
	}
	pad, bar := 0, 0
	if h >= 2 {
		bar = 1
	}
	if h >= 4 {
		pad = 1
	}
	var menu []string
	if p != nil && h >= 4 {
		if h < 7 {
			pad = 0
		}
		if h >= 5 {
			menu = append(menu, "")
		}
		count := min(6, max(1, len(p.matches)), h-2*pad-bar-len(menu)-2)
		start := max(0, min(p.index-count/2, len(p.matches)-count))
		for j := start; j < start+count; j++ {
			label := "no matches"
			marker := "  "
			if j < len(p.matches) {
				label = flat(p.matches[j].label)
				if j == p.index {
					marker = accent + ">" + reset + " "
				}
			}
			menu = append(menu, ansi.Truncate(marker+label, w, "")+reset)
		}
		menu = append(menu, "")
	}
	limit := h - 2*pad - bar - len(menu)
	first := max(0, min(i-limit/2, len(rows)-limit))
	last := min(len(rows), first+limit)
	m.cursorRow = len(lines) + pad + i - first
	lines = append(lines, field(rows[first:last], w, pad)...)
	lines = append(lines, menu...)
	if bar > 0 {
		var info g.Info
		if m.a != nil {
			info = m.a.Info()
		}
		if m.stepUsage != nil {
			info.Usage = *m.stepUsage
		}
		lines = append(lines, footer(info, w))
	}
	return lines, max(1, min(col+2, m.width))
}
func (m *ui) clearPrompt() string { return "\r" + up(m.cursorRow) + "\x1b[J" }

// Keep the terminal's primary buffer and scroll only the transcript.
type display struct {
	transcript                      bool
	width, height, row, col, bottom int
	lines                           []string
}

func (d *display) draw(m *ui, text string) string {
	lines, col := m.layout()
	repaintInput := m.repaintInput
	m.repaintInput = false
	// Keep the transcript anchored when the editor shrinks. New transcript
	// rows consume the freed space before scrolling again.
	old := d.bottom
	firstOutput := !d.transcript && text != ""
	d.transcript = d.transcript || firstOutput
	gap := 0
	if d.transcript {
		gap = 1
	}
	capacity := m.height - len(lines) + 1 - gap
	bottom := capacity
	if d.height == 0 {
		if old == 0 {
			old = capacity
		}
		old = min(old, capacity)
	}
	if old >= 1 && capacity >= 2 {
		bottom = min(old, capacity)
		if text != "" && bottom < capacity {
			bottom = min(capacity, bottom+strings.Count(ansi.Hardwrap(text, m.width, true), "\n"))
		}
	}
	if capacity >= 2 && bottom == 1 && text != "" {
		bottom = 2
	}
	d.bottom = bottom
	// Until the first output, the prompt occupies the transcript's trailing blank row.
	top := bottom + gap
	row := top + m.cursorRow
	prevBottom := old
	if firstOutput {
		prevBottom--
	}
	resize := d.width != m.width || d.height != m.height || prevBottom+len(d.lines) != bottom+len(lines)
	if !repaintInput && !resize && old == bottom && text == "" && row == d.row && m.pick == nil && m.form == nil {
		if frame, ok := d.inputDiff(lines, m.cursorRow, col); ok {
			d.lines, d.col = lines, col
			return frame
		}
	}
	var b strings.Builder
	if d.height == 0 {
		// Reserve space below the shell without overwriting preceding output.
		b.WriteString(strings.Repeat("\r\n", len(lines)-1+gap))
	} else if resize || old > bottom {
		old = max(1, min(old, m.height))
		if resize {
			fmt.Fprintf(&b, "\x1b[%d;1H\x1b[J", old)
		}
		if bottom >= 2 && old > bottom {
			fmt.Fprintf(&b, "\x1b[1;%dr\x1b[%d;1H%s\x1b[r", old, old, strings.Repeat("\n", old-bottom))
		}
	}
	if bottom >= 2 {
		if text != "" {
			// Clear former prompt rows before scrolling them into the transcript.
			if !resize {
				for y := old + 1; y <= bottom; y++ {
					fmt.Fprintf(&b, "\x1b[%d;1H\x1b[K", y)
				}
			}
			fmt.Fprintf(&b, "\x1b[1;%dr\x1b[%d;1H\x1b[K%s\x1b[r", bottom, min(old, bottom), strings.ReplaceAll(text, "\n", "\r\n"))
		}
		if d.transcript && (resize || text != "") {
			fmt.Fprintf(&b, "\x1b[%d;1H\x1b[K", bottom)
		}
	} else if text != "" {
		fmt.Fprintf(&b, "\x1b[1;1H\x1b[J%s", strings.ReplaceAll(text, "\n", "\r\n"))
		resize = true
	}
	for i, line := range lines {
		// Compare physical rows when the timer shifts the prompt's top edge.
		prev := bottom + i - prevBottom
		// Scrolling the transcript can leave stale cells even when the
		// empty input matches the cached row from the previous frame.
		if resize || prev < 0 || line != d.lines[prev] || (repaintInput && i == m.cursorRow) {
			fmt.Fprintf(&b, "\x1b[%d;1H\x1b[K%s", top+i, line)
		}
	}
	if b.Len() == 0 && row == d.row && col == d.col {
		return ""
	}
	fmt.Fprintf(&b, "\x1b[%d;%dH", row, col)
	d.lines, d.width, d.height, d.row, d.col = lines, m.width, m.height, row, col
	return "\x1b[?2026h" + b.String() + "\x1b[?2026l"
}
func horizontal(delta int) string {
	if delta < 0 {
		return fmt.Sprintf("\x1b[%dD", -delta)
	}
	if delta > 0 {
		return fmt.Sprintf("\x1b[%dC", delta)
	}
	return ""
}

// Write a single run of changed cells directly, without clearing the row or
// synchronizing a whole frame. Keep the normal renderer for complex changes.
func (d *display) inputDiff(lines []string, i, col int) (string, bool) {
	for j, line := range lines {
		if i != j && line != d.lines[j] {
			return "", false
		}
	}
	old, next := d.lines[i], lines[i]
	if old == next {
		return horizontal(col - d.col), true
	}
	for _, s := range []string{old, next} {
		if !strings.HasPrefix(s, fieldBG) || !strings.HasSuffix(s, reset) {
			return "", false
		}
	}
	old = old[len(fieldBG) : len(old)-len(reset)]
	next = next[len(fieldBG) : len(next)-len(reset)]
	start, x := 0, 1
	var run string
	for start == 0 || old != next {
		if old == "" || next == "" || old[0] == '\x1b' || next[0] == '\x1b' {
			return "", false
		}
		a, aw := ansi.FirstGraphemeCluster(old, ansi.GraphemeWidth)
		b, bw := ansi.FirstGraphemeCluster(next, ansi.GraphemeWidth)
		if aw != 1 || bw != 1 {
			return "", false
		}
		if a != b && start == 0 {
			start, run = x, next
		} else if a == b && start != 0 {
			return "", false
		}
		old, next = old[len(a):], next[len(b):]
		x++
	}
	if start == 0 {
		return "", false
	}
	return horizontal(start-d.col) + fieldBG + run[:len(run)-len(next)] + reset + horizontal(col-x), true
}
