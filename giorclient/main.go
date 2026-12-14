package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/ethanhamilthon/gior/giorclient/acp"
	"github.com/ethanhamilthon/gior/giorclient/client"
	"github.com/ethanhamilthon/gior/giorclient/rpc"
	"github.com/ethanhamilthon/gior/giorclient/tui"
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
	var o client.Options
	o.Mode = "tui"
	if len(os.Args) > 1 && (os.Args[1] == "rpc" || os.Args[1] == "acp") {
		o.Mode = os.Args[1]
		os.Args = append(os.Args[:1], os.Args[2:]...)
	}
	flag.StringVar(&o.Home, "home", home, "Gior data directory")
	flag.StringVar(&o.ID, "resume", "", "session ID")
	flag.StringVar(&o.Provider, "provider", "", "provider name")
	flag.StringVar(&o.Model, "model", "", "model ID")
	flag.StringVar(&o.Effort, "effort", "", "reasoning effort")
	flag.BoolVar(&o.NoPlugins, "no-plugins", false, "skip user plugins")
	flag.Func("exclude", "comma-separated REPL builtins to disable (repeatable)", func(v string) error {
		for _, n := range strings.Split(v, ",") {
			o.ExcludeBuiltins = append(o.ExcludeBuiltins, strings.TrimSpace(n))
		}
		return nil
	})

	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("gior", version)
		return nil
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if o.Mode != "tui" {
		go func() { <-ctx.Done(); os.Stdin.Close() }()
		if o.Mode == "acp" {
			return acp.Serve(ctx, o, os.Stdin, os.Stdout)
		}
		return rpc.Serve(ctx, o, os.Stdin, os.Stdout)
	}
	return tui.Run(ctx, o)
}
