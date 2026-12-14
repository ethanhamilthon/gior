package main

import (
	"context"
	"flag"
	"fmt"
	g "github.com/ethanhamilthon/gior/giorlib"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	home := os.Getenv("GIOR_HOME")
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		home = filepath.Join(h, ".gior")
	}
	var o g.Options
	flag.StringVar(&o.Home, "home", home, "Gior data directory")
	flag.StringVar(&o.ID, "resume", "", "session ID")
	flag.StringVar(&o.Provider, "provider", "", "provider name")
	flag.StringVar(&o.Model, "model", "", "model ID")
	flag.StringVar(&o.Effort, "effort", "", "reasoning effort")
	flag.BoolVar(&o.NoPlugins, "no-plugins", false, "skip user init.lua and plugins")
	flag.Func("exclude", "comma-separated REPL builtins to disable (repeatable)", func(v string) error {
		for _, n := range strings.Split(v, ",") {
			o.ExcludeBuiltins = append(o.ExcludeBuiltins, strings.TrimSpace(n))
		}
		return nil
	})
	rpc := flag.Bool("rpc", false, "JSON-RPC over stdin/stdout")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("gior", version)
		return nil
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if *rpc || flag.Arg(0) == "rpc" {
		go func() { <-ctx.Done(); os.Stdin.Close() }()
		return serve(ctx, o, os.Stdin, os.Stdout)
	}
	if o.ID == "" && o.Provider == "" {
		if sessions, err := g.ListSessions(ctx, o.Home); err == nil && len(sessions) > 0 {
			i := sessions[0]
			o.Provider = i.Provider
			if o.Model == "" {
				o.Model = i.Model
			}
			if o.Effort == "" {
				o.Effort = i.Effort
			}
		}
	}
	ui, err := newUI(ctx, o)
	if err != nil {
		return err
	}
	defer func() { ui.a.Close() }()
	return ui.run()
}
