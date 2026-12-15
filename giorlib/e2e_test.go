//go:build live

package giorlib

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func liveSettings(t *testing.T) (Provider, TurnOptions) {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	source := url.URL{Scheme: "file", Path: filepath.Join(home, ".gior", "main.db"), RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite3", source.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	var opts TurnOptions
	err = db.QueryRowContext(t.Context(), `SELECT json_extract(data,'$.Provider'), json_extract(data,'$.Model'), json_extract(data,'$.Effort')
 FROM sessions ORDER BY json_extract(data,'$.CWD') = ? DESC, updated DESC LIMIT 1`, root).Scan(&opts.Provider, &opts.Model, &opts.Effort)
	if err != nil {
		t.Fatalf("read session settings from ~/.gior: %v", err)
	}
	p, err := lookupProvider(t.Context(), db, opts.Provider)
	if err != nil {
		t.Fatal(err)
	}
	return p, opts
}

func liveTurn(t *testing.T, prompt string) (string, string) {
	t.Helper()
	p, opts := liveSettings(t)
	home := t.TempDir()
	t.Setenv("GIOR_HOME", home)
	opts.CWD = t.TempDir()
	opts.Input.Text = prompt
	rt, err := Open(Options{Database: filepath.Join(home, "main.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	if err := rt.SaveProvider(ctx, p); err != nil {
		t.Fatal(err)
	}
	turn, err := rt.Turn(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	var text, output strings.Builder
	var status string
	for e := range turn.Event() {
		switch e.Kind {
		case "text.delta":
			text.WriteString(e.Text)
		case "tool.finished":
			output.WriteString(e.Text)
		case "turn.finished":
			status = e.Text
		}
	}
	if status != "completed" {
		t.Fatalf("%s/%s: turn status %q (context: %v)", p.Name, opts.Model, status, ctx.Err())
	}
	return strings.TrimSpace(text.String()), strings.TrimSpace(output.String())
}

func TestStream(t *testing.T) {
	text, _ := liveTurn(t, "Without using tools, reply with exactly GIOR_OK and nothing else.")
	if text != "GIOR_OK" {
		t.Fatalf("unexpected streamed response: %q", text)
	}
}

func TestLuaRoundTrip(t *testing.T) {
	text, output := liveTurn(t, "Call the Lua tool exactly once with print(137 * 29). Then reply with just the number printed by the tool.")
	if output != "3973" || text != output {
		t.Fatalf("Lua output %q, response %q", output, text)
	}
}
