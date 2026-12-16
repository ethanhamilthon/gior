package tui

import (
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"github.com/ethanhamilthon/gior/giorclient/client"
	g "github.com/ethanhamilthon/gior/giorlib"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func (m *ui) eventFrame(e g.Event) (string, bool) {
	previous := m.phase
	text := m.event(e)
	switch e.Kind {
	case "reasoning.delta", "text.delta", "tool.delta", "tool.output.delta":
		return text, text != "" || m.phase != previous
	}
	return text, true
}

func (m *ui) event(e g.Event) string {
	t := m.palette()
	if e.Kind == "input.accepted" || e.Kind == "input.rejected" {
		if m.awaitingFirst {
			m.awaitingFirst = false
		} else if m.steering != nil && e.Text == m.steerText {
			if e.Kind == "input.accepted" {
				m.input.Reset()
			}
			m.steering, m.steerText = nil, ""
		}
	}
	switch e.Kind {
	case "tool.streaming":
		if m.phase != stream {
			m.beginPhase(stream)
		}
	case "tool.delta":
		m.countDelta(stream, e.Text)
	case "tool.output.delta":
		m.countDelta(code, e.Text)
	case "skill.read":
		m.tracker.info(m.ctx, []any{"note", "skill"})
	case "note":
		m.tracker.info(m.ctx, []any{"note", e.Text})
	case "tool.started":
		m.beginPhase(code)
		return m.flush()
	case "tool.finished":
		m.step.output += len(e.Text)
		if msg, ok := luaError(e.Text); ok {
			m.step.failed = true
			if m.step.err == "" {
				m.step.err = msg
			}
		}
	case "stream.reset":
		m.beginPhase(request)
		m.markdown = markdownBuffer{}
		m.provisional.Reset()
	case "stream.retry":
		return m.message(t.system("Reconnecting... " + flat(e.Text)))
	case "step.started":
		m.beginPhase(request)
		m.streaming = true
		m.provisional.Reset()
		m.step = stepState{started: time.Now()}
		m.tracker.info(m.ctx, []any{"step"})
	case "step.finished":
		m.stepUsage = e.Usage
		return m.flush() + m.finishStep(false)
	case "turn.started":
		m.reportedError = false
		m.busy = true
		m.started = time.Now()
		m.beginPhase(request)
		m.live.Reset()
	case "reasoning.delta":
		if e.Text != "" && m.phase != reasoning {
			m.step.thought = "" // The live row shows only the current reasoning run.
		}
		m.countDelta(reasoning, e.Text)
		if e.Text != "" {
			m.step.thought = tail(m.step.thought+e.Text, thoughtBytes)
			if m.step.thinkFirst.IsZero() {
				m.step.thinkFirst = time.Now()
			}
			m.step.thinkLast = time.Now()
		}
	case "text.delta":
		if m.streaming {
			m.provisional.WriteString(e.Text)
		} else {
			m.live.WriteString(e.Text)
		}
		m.countDelta(stream, e.Text)
		return m.reasoningRow(e.Text) + m.reply(e.Text, false)
	case "input.accepted":
		m.repaintInput = true
		if e.Text == "" && m.tracker.takeImage() != "" {
			// Image-only input has nothing to show as a user message.
			return m.flush()
		}
		if text := client.Visible(e.Text); text != "" || e.Text == "" {
			return m.flush() + m.message(m.userBlock(text))
		}
		return m.flush()
	case "input.rejected":
		if e.Text != "" && client.Visible(e.Text) == "" {
			return m.flush()
		}
		if e.Text == "" {
			if m.tracker.takeImage() != "" {
				return m.flush() + m.message(t.system("Not sent: image"))
			}
		}
		return m.flush() + m.message(t.system("Not sent: "+flat(client.Visible(e.Text))))
	case "error":
		m.reportedError = true
		return m.flush() + m.message(t.negative+"-- error: "+flat(e.Text)+reset)
	case "warning", "activity", "notice":
		return m.message(t.system(flat(e.Text)))
	case "turn.finished":
		if m.turn != nil {
			m.a.Selected().Finished(m.turn)
			m.turn = nil
		}
		m.stepUsage = nil
		m.busy = false
		m.steering, m.steerText = nil, ""
		if m.a != nil {
			m.a.Refresh(m.ctx)
		}
		started := m.started
		m.started = time.Time{}
		if m.live.Len() > 0 {
			m.last = m.live.String()
			m.live.Reset()
		}
		out := m.flush() + m.finishStep(true)
		if e.Text != "completed" {
			if e.Text != "failed" || !m.reportedError {
				out += m.message(t.system(flat(e.Text)))
			}
			m.reportedError = false
		} else if !started.IsZero() {
			out += m.row(m.turnRow(t, t.timer("✓", time.Since(started))))
		}

		return out
	}
	return ""
}
func (m *ui) statusSeparator() string {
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
	m.lastRow = false
	return m.statusSeparator() + s + "\n"
}

// row prints a status row; consecutive rows stay together without blank lines.
func (m *ui) row(s string) string {
	sep := ""
	if !m.lastRow {
		sep = m.statusSeparator()
	}
	m.hasMessage, m.lastRow = true, true
	return sep + s + "\n"
}

func (m *ui) reply(delta string, final bool) string {
	m.markdown.tokens = m.palette()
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

const frameInterval = 100 * time.Millisecond

// starFrames is the spinner shared by the turn timer and the live step row.
var starFrames = [...]string{"·", "✢", "✳", "✶", "✻", "✽", "✻", "✶", "✳", "✢"}

// turnRow renders the turn summary: elapsed time, file changes, tools and background tasks.
func (m *ui) turnRow(t tokens, prefix string) string {
	return strings.Join(m.turnSummary(t, prefix, true), t.subtle+" · "+reset)
}

// turnSummary lists elapsed time, file changes, tools and optionally background tasks.
func (m *ui) turnSummary(t tokens, prefix string, background bool) []string {
	p := m.tracker.snapshot().turn
	parts := []string{prefix}
	if d := p.diff(t); d != "" {
		parts = append(parts, d)
	}
	if n := p.tools(); n > 0 {
		parts = append(parts, t.muted+plural(n, "tool")+reset)
	}
	if background && m.a != nil {
		if n := m.a.Selected().Running(); n > 0 {
			parts = append(parts, t.muted+plural(n, "background task")+reset)
		}
	}
	return parts
}
func formatElapsed(d time.Duration) string {
	s := int64(d / time.Second)
	if s < 60 {
		return strconv.FormatInt(s, 10) + "s"
	}
	if s%60 == 0 {
		return fmt.Sprintf("%dm", s/60)
	}
	return fmt.Sprintf("%dm%ds", s/60, s%60)
}
func (t tokens) timer(symbol string, elapsed time.Duration) string {
	return fmt.Sprintf("%s%s \x1b[1m%s%s", t.accent, symbol, formatElapsed(elapsed), reset)
}

// footerStatus is the footer's middle: turn summary while busy, otherwise
// background tasks, plus steering; empty when there is nothing to show.
func (m *ui) footerStatus(t tokens) string {
	var parts []string
	if m.busy && !m.started.IsZero() {
		parts = append(parts, m.turnSummary(t, t.muted+formatElapsed(time.Since(m.started))+reset, false)...)
	} else if m.a != nil {
		if n := m.a.Selected().Running(); n > 0 {
			parts = append(parts, t.muted+plural(n, "background task")+reset)
		}
	}
	if m.steering != nil {
		parts = append(parts, t.accent+"steering..."+reset)
	}
	return strings.Join(parts, t.subtle+" · "+reset)
}

func (t tokens) footer(info g.Info, meta client.ModelInfo, center string, w int) string {
	dim := func(s string) string { return t.subtle + s + t.muted }
	model := flat(info.Model)
	if model != "" {
		effort := flat(info.Effort)
		if effort == "" {
			effort = "default"
		}
		model += dim("/" + effort)
	}
	u := info.Usage
	cache := cachePercent(u.Cached, u.CacheBase) + dim("/"+cachePercent(u.LastCached, u.LastCacheBase))
	stats := dim("↑") + usageValue(u.Input) + " " + dim("↓") + usageValue(u.Output) +
		" " + dim("C") + cache + " " + dim("CTX") + usageValue(u.Context)

	base := stats
	if meta.Context > 0 {
		limit := usageValue(meta.Context)
		if meta.Context%1_000_000 == 0 {
			limit = strconv.Itoa(meta.Context/1_000_000) + "M"
		} else if meta.Context%1000 == 0 {
			limit = strconv.Itoa(meta.Context/1000) + "K"
		}
		stats += dim("/" + limit)
	}
	if meta.Priced && u.HasCost {
		prefix := " "
		if u.PartialCost {
			prefix = " ≥"
		}
		stats += prefix + dim("$") + fmt.Sprintf("%.3f", u.CostUSD)
	}
	if ansi.StringWidth(stats) > w {
		stats = base
	}
	if ansi.StringWidth(stats) > w {
		stats = ""
	}
	model = ansi.Truncate(model, max(0, w-ansi.StringWidth(stats)-1), "…")
	mw, sw := ansi.StringWidth(model), ansi.StringWidth(stats)
	// Center the status in the line, shifting it right of the model when needed.
	if room := w - mw - sw - 4; center != "" && room >= 8 {
		center = ansi.Truncate(center, room, "…") + reset
		cw := ansi.StringWidth(center)
		x := min(max((w-cw)/2, mw+2), w-sw-2-cw)
		return t.muted + model + spaces(x-mw) + center + t.muted + spaces(w-x-cw-sw) + stats + reset
	}
	return t.muted + model + spaces(w-mw-sw) + stats + reset
}
func up(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf("\x1b[%dA", n)
}

const reset = "\x1b[0m"

func (t tokens) field(rows []inputRow, w, pad int) []string {
	blank := t.surface + spaces(w) + reset
	var lines []string
	if pad > 0 {
		lines = append(lines, blank)
	}
	for _, row := range rows {
		s := ansi.Truncate(" "+row.text, w, "")
		lines = append(lines, t.surface+s+spaces(w-ansi.StringWidth(s))+reset)
	}
	if pad > 0 {
		lines = append(lines, blank)
	}
	return lines
}
func (m *ui) userBlock(text string) string {
	t := m.palette()
	rows, _, _ := (editor{left: clean(text)}).rows(m.inputWidth(), t)
	return strings.Join(t.field(rows, max(0, m.width-1), 1), "\n") + "\n"
}

type phase int

const (
	request phase = iota
	reasoning
	stream
	code
)

func (m *ui) beginPhase(p phase) {
	m.phase, m.phaseStarted, m.written = p, time.Now(), 0
}
func (m *ui) countDelta(p phase, text string) {
	if text == "" {
		return
	}
	if m.phase != p {
		m.beginPhase(p)
	}
	m.written += len(text)
}

// stepState describes the model step in progress.
type stepState struct {
	started, thinkFirst, thinkLast time.Time
	output                         int // Tool output bytes.
	failed                         bool
	err                            string // First 50 characters of the first Lua error.
	thought                        string // Latest reasoning text for the live row.
}

// thoughtBytes bounds the reasoning text kept for the live row.
const thoughtBytes = 1024

// tail returns at most n trailing bytes of s, starting at a rune boundary.
func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[len(s)-n:]
	for len(s) > 0 && !utf8.RuneStart(s[0]) {
		s = s[1:]
	}
	return s
}

// fitTail returns the end of s that fits width cells, marked with "…" when cut.
func fitTail(s string, width int) string {
	if ansi.StringWidth(s) <= width {
		return s
	}
	r := []rune(s)
	w, i := 1, len(r)
	for i > 0 {
		rw := ansi.StringWidth(string(r[i-1]))
		if w+rw > width {
			break
		}
		w += rw
		i--
	}
	return "…" + string(r[i:])
}

// chunkPrefix matches Lua location prefixes such as `[string "gior"]:34: ` and `agent:1: `.
var chunkPrefix = regexp.MustCompile(`(\[string "[^"]*"\]|agent):\d+: `)

// luaError returns the shortened Lua error line that ends a failed tool result.
func luaError(text string) (string, bool) {
	i := strings.LastIndex(text, "Lua error: ")
	if i < 0 || i > 0 && text[i-1] != '\n' {
		return "", false
	}
	msg := chunkPrefix.ReplaceAllString(flat(text[i+len("Lua error: "):]), "")
	if r := []rune(msg); len(r) > 50 {
		msg = string(r[:50]) + "…"
	}
	return msg, true
}

// Right column widths of step rows: "59m59s" and "16.5 KB".
const timeWidth, sizeWidth = 6, 7

// stepMetrics right-aligns time and size into fixed columns so rows line up.
func stepMetrics(elapsed time.Duration, size int) string {
	s := ""
	if size > 0 {
		s = formatKB(size)
	}
	return padLeft(formatElapsed(elapsed), timeWidth) + "  " + padLeft(s, sizeWidth)
}

func padLeft(s string, n int) string { return spaces(n-ansi.StringWidth(s)) + s }

func formatKB(n int) string {
	if n < 1024 {
		return strconv.Itoa(n) + " B"
	}
	return strings.TrimSuffix(strconv.FormatFloat(float64(n)/1024, 'f', 1, 64), ".0") + " KB"
}

// finishStep commits the row for the step in progress, if any.
func (m *ui) finishStep(interrupted bool) string {
	if m.step.started.IsZero() {
		return ""
	}
	if interrupted {
		m.step.failed = true
	}
	s := m.step
	if !s.failed && s.err == "" && s.output == 0 && s.thinkFirst.IsZero() && len(m.tracker.snapshot().step.parts(m.palette())) == 0 {
		// A step that only wrote text has nothing to report; its text is already printed.
		m.step = stepState{}
		return ""
	}
	row := m.stepRow(m.palette(), false)
	m.step = stepState{}
	return m.row(row)
}

// reasoningRow prints the step row before the step's first text, so reasoning
// appears above the reply it led to. The rest of the step gets its own row.
func (m *ui) reasoningRow(text string) string {
	s := m.step
	if text == "" || s.started.IsZero() || s.thinkFirst.IsZero() || s.failed || s.output > 0 ||
		len(m.tracker.snapshot().step.parts(m.palette())) > 0 {
		return ""
	}
	row := m.stepRow(m.palette(), false)
	m.step = stepState{started: time.Now()}
	m.tracker.info(m.ctx, []any{"step"})
	return m.row(row)
}

// stepRow renders "<status> · files · tools · notes · Ns reasoning" with time and size on the right.
// While the model reasons, the live row shows its latest reasoning text instead of the reasoning time.
func (m *ui) stepRow(t tokens, live bool) string {
	s := m.step
	if s.started.IsZero() {
		s.started = m.started // Between steps the live row shows the turn time.
	}
	elapsed := time.Since(s.started)
	var status, right string
	if live {
		label := [...]string{"fetch", "reason", "stream", "code"}[m.phase]
		status = t.accent + "[" + starFrames[elapsed/frameInterval%time.Duration(len(starFrames))] + " " + label + "]" + reset
		size := 0
		if m.phase != request {
			size = m.written
		}
		right = stepMetrics(elapsed, size)
	} else {
		status = t.accent + "✓" + reset
		if s.failed {
			status = t.negative + "✗" + reset
		}
		right = stepMetrics(elapsed, s.output)
	}
	var parts []string
	if s.err != "" {
		parts = append(parts, t.negative+s.err+reset)
	}
	parts = append(parts, m.tracker.snapshot().step.parts(t)...)
	thinking := live && m.phase == reasoning
	// Reasoning time is the least important detail, so it goes last and is truncated first.
	// While the model is still reasoning, the row shows its latest text instead.
	if !s.thinkFirst.IsZero() && !thinking {
		secs := max(1, int((s.thinkLast.Sub(s.thinkFirst)+time.Second/2)/time.Second))
		parts = append(parts, fmt.Sprintf("%s%ds reasoning%s", t.muted, secs, reset))
	}
	left := status
	if len(parts) > 0 {
		left += " " + strings.Join(parts, t.subtle+" · "+reset)
	}
	if thought := flat(s.thought); thinking && thought != "" {
		if room := m.width - 1 - ansi.StringWidth(right) - 2 - ansi.StringWidth(left) - 1; room >= 8 {
			left += " " + t.muted + fitTail(thought, room) + reset
		}
	}
	return alignRight(left, t.muted+right+reset, max(0, m.width-1))
}

// alignRight pads left and right apart to width, truncating left first.
func alignRight(left, right string, width int) string {
	rw := ansi.StringWidth(right)
	room := width - rw - 2
	if room < 12 {
		return ansi.Truncate(left, width, "…") + reset
	}
	left = ansi.Truncate(left, room, "…") + reset
	return left + spaces(width-ansi.StringWidth(left)-rw) + right
}

type composerCache struct {
	accent          string
	editor          editor
	width, row, col int
	rows            []inputRow
}

func (m *ui) composerRows(e editor, t tokens) ([]inputRow, int, int) {
	width := m.inputWidth()
	if m.active != nil || m.pick != nil {
		return e.rows(width, t)
	}
	c := &m.wrapped
	if c.width != width || c.editor != e || c.accent != t.accent {
		c.accent = t.accent
		c.editor, c.width = e, width
		c.rows, c.row, c.col = e.rows(width, t)
	}
	return c.rows, c.row, c.col
}

func (m *ui) layout() ([]string, int) {
	w := max(0, m.width-1)
	e := m.input
	p := m.pick
	t := m.palette()
	saved := t.accent
	if p != nil && p.command == "accent" && len(p.matches) > 0 {
		if a := color(p.matches[p.index].value, false); a != "" {
			t.accent = a
		}
	}
	if m.active != nil && m.active.op == "ask" {
		e = m.answer
	} else if p == nil {
		p = m.slash()
	} else if p.command == "@" {
		e.InsertString("@" + inline(p.dir+p.query))
	} else {
		e = editor{left: quoteLiteral.Replace(inline(p.query))}
	}
	rows, i, col := m.composerRows(e, t)
	h := max(1, m.height-2)
	var lines []string
	m.liveRow = m.busy && !m.started.IsZero() && h >= 3
	if m.liveRow {
		// The live step row replaces the turn summary until the turn finishes.
		lines = append(lines, m.stepRow(t, true), "")
		h -= len(lines)
	}
	var heading string
	if m.active != nil {
		heading = m.active.args[0].(string)
	} else if p != nil && p.command != "/" && p.command != "@" {
		heading = flat(p.title)
	}
	// Reserve the cursor row and footer, then at least one option and title
	// row before spending remaining space on gaps and input padding.
	bar := min(1, h-1)
	room := h - bar - 1
	options := p != nil && room > 0
	if options {
		room--
	}
	var title []string
	if heading != "" && room > 0 {
		if rendered := t.renderMarkdown(heading, w); rendered != "" {
			title = strings.Split(rendered, "\n")
			room--
		}
	}
	var pinned []string
	if m.pin != nil && p == nil && m.active == nil {
		pinned = m.pin.view(t, w, room)
		room -= len(pinned)
	}
	gaps := 0
	if options || len(title) > 0 {
		gaps = 2
	}
	if options && len(title) > 0 {
		gaps++
	}
	spaced := room >= gaps
	if spaced {
		room -= gaps
	}
	pad := 0
	if room >= 2 {
		pad = 1
		room -= 2
	}
	var menu []string
	if spaced && gaps > 0 {
		menu = append(menu, "")
	}
	if len(title) > 0 {
		n := min(len(title), 1+room)
		menu = append(menu, title[:n]...)
		room -= n - 1
		if spaced {
			menu = append(menu, "")
		}
	}
	if options {
		count := min(6, max(1, len(p.matches)), 1+room)
		start := max(0, min(p.index-count/2, len(p.matches)-count))
		for j := start; j < start+count; j++ {
			label := "no matches"
			marker := "  "
			if j < len(p.matches) {
				label = flat(p.matches[j].label)
				if p.command == "accent" {
					label = accentLabel(p.matches[j], saved)
				}
				if j == p.index {
					marker = t.accent + ">" + reset + " "
				}
			}
			menu = append(menu, ansi.Truncate(marker+label, w, "")+reset)
		}
		if spaced {
			menu = append(menu, "")
		}
	}
	limit := h - 2*pad - bar - len(menu) - len(pinned)
	first := max(0, min(i-limit/2, len(rows)-limit))
	last := min(len(rows), first+limit)
	m.cursorRow = len(lines) + pad + i - first
	lines = append(lines, t.field(rows[first:last], w, pad)...)
	lines = append(lines, menu...)
	lines = append(lines, pinned...)
	if bar > 0 {
		var info g.Info
		var meta client.ModelInfo
		if m.a != nil {
			info = m.a.Info()
			meta = m.a.ModelInfo(info)
		}
		if m.stepUsage != nil {
			info.Usage = *m.stepUsage
		}
		lines = append(lines, t.footer(info, meta, m.footerStatus(t), w))
	}
	return lines, max(1, min(col+2, m.width))
}
func (m *ui) clearPrompt() string { return "\r" + up(m.cursorRow) + "\x1b[J" }

// Keep the terminal's primary buffer and scroll only the transcript.
type display struct {
	transcript                      bool
	width, height, row, col, bottom int
	gap                             int // Blank rows between the transcript and the prompt.
	lines                           []string
}

func (d *display) draw(m *ui, text string) string {
	fieldBG := m.palette().surface
	lines, col := m.layout()
	repaintInput := m.repaintInput
	m.repaintInput = false
	// Keep the transcript anchored when the editor shrinks. New transcript
	// rows consume the freed space before scrolling again.
	old := d.bottom
	firstOutput := !d.transcript && text != ""
	d.transcript = d.transcript || firstOutput
	gap := 0
	if d.transcript && !(m.liveRow && m.lastRow) {
		// The live step row continues committed status rows without a blank line.
		gap = 1
	}
	gapChanged := d.height != 0 && gap != d.gap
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
	resize := d.width != m.width || d.height != m.height || prevBottom+len(d.lines) != bottom+len(lines) || gapChanged
	if !repaintInput && !resize && old == bottom && text == "" && row == d.row && m.pick == nil && m.active == nil {
		if frame, ok := d.inputDiff(fieldBG, lines, m.cursorRow, col); ok {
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
		if d.transcript && gap > 0 && (resize || text != "") {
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
		if resize || prev < 0 || (gap == 0 && text != "") || line != d.lines[prev] || (repaintInput && strings.HasPrefix(line, fieldBG)) {
			fmt.Fprintf(&b, "\x1b[%d;1H\x1b[K%s", top+i, line)
		}
	}
	if b.Len() == 0 && row == d.row && col == d.col {
		return ""
	}
	fmt.Fprintf(&b, "\x1b[%d;%dH", row, col)
	d.lines, d.width, d.height, d.row, d.col, d.gap = lines, m.width, m.height, row, col, gap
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
func (d *display) inputDiff(fieldBG string, lines []string, i, col int) (string, bool) {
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
