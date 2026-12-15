package giorlib

import (
	"context"
	"errors"
	"strings"
)

// completionOptions selects a configured provider and model independently of any session.
type completionOptions struct {
	Images                          []string
	Provider, Model, Effort, System string
}

// Complete returns one tool-free assistant response and per-request token usage.
func (r *Runtime) complete(ctx context.Context, prompt string, opts completionOptions) (string, Usage, error) {
	if !validEffort(opts.Effort) {
		return "", Usage{}, errors.New("unsupported effort")
	}
	if opts.Provider == "" || opts.Model == "" {
		return "", Usage{}, errors.New("provider and model required")
	}
	if err := ctx.Err(); err != nil {
		return "", Usage{}, err
	}
	in, err := (Input{prompt, opts.Images}).record()
	if err != nil {
		return "", Usage{}, err
	}
	p, err := lookupProvider(ctx, r.db, opts.Provider)
	if err != nil {
		return "", Usage{}, err
	}
	body := payload(p.Protocol, Info{Model: opts.Model, Effort: opts.Effort}, opts.System, []Record{in}, false)
	rec, u, err := sendStream(ctx, p, body, func(string, string) {})
	if ctx.Err() != nil {
		return "", Usage{}, ctx.Err()
	}
	if errors.Is(err, errUnexpectedCall) || len(rec.Calls) > 0 {
		return "", Usage{}, errUnexpectedCall
	}
	// Provider errors can echo authentication headers or request content.
	if err != nil {
		return "", Usage{}, errors.New("provider completion failed")
	}
	return rec.Text, u, nil
}

var errUnexpectedCall = errors.New("unexpected tool call")

// Reject tool intent even when a provider omits arguments or the final call event.
func unexpectedCall(v object) bool {
	for _, raw := range items(v["choices"]) {
		c := obj(raw)
		d := obj(c["delta"])
		if d == nil {
			d = obj(c["message"])
		}
		if len(items(d["tool_calls"])) > 0 || d["function_call"] != nil || c["finish_reason"] == "tool_calls" || c["finish_reason"] == "function_call" {
			return true
		}
	}
	if strings.HasSuffix(str(obj(v["content_block"])["type"]), "tool_use") || obj(v["delta"])["stop_reason"] == "tool_use" {
		return true
	}
	if strings.HasSuffix(str(obj(v["item"])["type"]), "_call") {
		return true
	}
	for _, raw := range items(obj(v["response"])["output"]) {
		if strings.HasSuffix(str(obj(raw)["type"]), "_call") {
			return true
		}
	}
	return false
}
