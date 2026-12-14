//go:build integration

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	g "github.com/ethanhamilthon/gior/giorlib"
)

// Exercise physical rows and scrollback, not just the composer's logical lines.
func TestActivityScrollback(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("needs tmux")
	}
	m := ui{width: 80, height: 24, tracker: new(tracker)}
	m.tracker.latest.Store(&progress{added: 7})
	var d display
	frames := d.draw(&m, "")
	for _, event := range []g.Event{
		{Kind: "turn.started"}, {Kind: "text.delta", Text: "answer"}, {Kind: "turn.finished", Text: "completed"},
		{Kind: "turn.started"}, {Kind: "text.delta", Text: "comment"}, {Kind: "tool.started"}, {Kind: "turn.finished", Text: "cancelled"},
		{Kind: "turn.started"}, {Kind: "text.delta", Text: "partial"}, {Kind: "error", Text: "failed"}, {Kind: "turn.finished", Text: "failed"},
	} {
		frames += d.draw(&m, m.event(event))
	}
	if !strings.Contains(frames, "writing...") {
		t.Fatal("missing live status")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "frames"), []byte(frames), 0600); err != nil {
		t.Fatal(err)
	}
	tmux := func(args ...string) *exec.Cmd {
		cmd := exec.Command("tmux", append([]string{"-S", "./s", "-f", "/dev/null"}, args...)...)
		cmd.Dir = dir
		return cmd
	}
	if out, err := tmux("new-session", "-d", "-x80", "-y24", "stty -opost; cat frames; sleep 5").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	defer tmux("kill-server").Run()
	for deadline := time.Now().Add(2 * time.Second); ; {
		out, err := tmux("capture-pane", "-p", "-S", "-").CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		screen := string(out)
		if strings.Contains(screen, "failed") {
			if !strings.Contains(screen, "answer") || !strings.Contains(screen, "comment") || !strings.Contains(screen, "partial") || strings.Contains(screen, "writing...") || strings.Count(screen, "+7/-0") != 1 {
				t.Fatalf("stale activity:\n%s", screen)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal(screen)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
