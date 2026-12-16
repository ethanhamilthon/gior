package giorlib

import (
	"encoding/json"
	"fmt"
	"strings"
)

type object = map[string]any

func str(x any) string     { v, _ := x.(string); return v }
func number(x any) int     { v, _ := x.(float64); return int(v) }
func obj(x any) object     { v, _ := x.(object); return v }
func items(x any) []any    { v, _ := x.([]any); return v }
func encoded(v any) string { b, _ := json.Marshal(v); return string(b) }
func textBlock(proto, text string) object {
	kind := "text"
	if proto == "responses" {
		kind = "input_text"
	}
	return object{"type": kind, "text": text}
}

// humanSize shows the request weight so the model can see what is worth dropping.
func humanSize(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", (n+512)>>10)
	}
	return fmt.Sprintf("%d B", n)
}

// imageBlocks labels live images with their encoded size before the image itself.
func imageBlocks(proto string, img Image) []any {
	if img.Dropped {
		return []any{textBlock(proto, fmt.Sprintf(`[image dropped, use recover(%q) if you need it]`, img.ID))}
	}
	label := textBlock(proto, fmt.Sprintf(`[image, %s; drop_images({keep=N}) when no longer needed]`, humanSize(len(img.Data))))
	return []any{label, imageBlock(proto, img)}
}
func imageBlock(proto string, img Image) object {
	url := "data:" + img.MIME + ";base64," + img.Data
	switch proto {
	case "messages":
		return object{"type": "image", "source": object{"type": "base64", "media_type": img.MIME, "data": img.Data}}
	case "responses":
		return object{"type": "input_image", "image_url": url}
	}
	return object{"type": "image_url", "image_url": object{"url": url}}
}

const DefaultOutputSize = 8 << 10

func formatSize(n int) string {
	if n >= 1<<10 && n%(1<<10) == 0 {
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

// luaDescription advertises the per-call output cap so the model can plan around it.
func luaDescription(limit int) string {
	return fmt.Sprintf(`Persistent Lua 5.4 Agent REPL per session. Globals persist. Use print(...) for output. Safe standard libraries and registered functions only; no io, os, debug, package, require, load, loadfile or dofile.
Output per call is capped at %s; longer output loses its middle. Keep results in variables and print only what you need.
`, formatSize(limit)) + luaRules
}

const luaRules = `

Context is limited and the whole history is resent with every request, so large tool outputs and images slow down and cost every later step.
Drop content once you have captured what you need from it: superseded file reads, build and test logs after the fix, long listings and search results, finished exploration. Keep content you still need to read verbatim.
Images are the heaviest content. After you have checked a screenshot or preview and noted the result, call drop_images({keep=N}) and keep only the images you still compare against.
Use drop(id, ...) to drop tool outputs, drop_images() to drop all images or drop_images({keep=N}) to keep the latest N. Use recover(id, ...) to restore dropped content. Dropping never deletes data, so prefer dropping over keeping stale content.
Before dropping, leave a Lua comment (--) recording the concrete facts you may still need, not just what you inspected.`

// payload builds a request body; an empty tool description omits the Lua tool.
func payload(p string, i Info, system string, history []Record, tool string) object {
	tools := tool != ""
	schema := object{"type": "object", "properties": object{"code": object{"type": "string"}}, "required": []string{"code"}, "additionalProperties": false}
	fn := object{"name": "lua", "description": tool, "parameters": schema}
	body := object{"model": i.Model, "stream": true}
	var msgs []any
	effort := i.Effort
	if effort == "none" {
		effort = ""
	}
	switch p {
	case "chat":
		if tools || system != "" {
			msgs = append(msgs, object{"role": "system", "content": system})
		}
		if tools {
			body["tools"] = []any{object{"type": "function", "function": fn}}
		}
		body["stream_options"] = object{"include_usage": true}
		if effort != "" {
			body["reasoning_effort"] = effort
		}
	case "messages":
		body["max_tokens"] = 8192
		if tools || system != "" {
			body["system"] = system
		}
		if tools {
			body["tools"] = []any{object{"name": "lua", "description": fn["description"], "input_schema": schema}}
		}
		if effort != "" {
			body["thinking"] = object{"type": "adaptive"}
			body["output_config"] = object{"effort": effort}
		}
	case "responses":
		fn["type"] = "function"
		if tools {
			body["tools"] = []any{fn}
		}
		if tools || system != "" {
			body["instructions"] = system
		}
		body["store"] = false
		if effort != "" {
			body["reasoning"] = object{"effort": effort, "summary": "auto"}
			body["include"] = []string{"reasoning.encrypted_content"}
		}
	}
	var pendingImages []any
	for index, r := range history {
		if r.Role == "tool" && r.ID != "" {
			if r.Dropped {
				r.Text = fmt.Sprintf(`[dropped, use recover(%q) if you need it]`, r.ID)
			} else {
				r.Text = fmt.Sprintf(`[use drop(%q) to drop this output, %s]`, r.ID, humanSize(len(r.Text))) + "\n" + r.Text
			}
		}
		if r.Source != p {
			r.Reasoning = nil
			r.ReasoningText = ""
		}
		if r.Role == "user" && len(r.Images) > 0 {
			blocks := []any{}
			if r.Text != "" {
				kind := "text"
				if p == "responses" {
					kind = "input_text"
				}
				blocks = append(blocks, object{"type": kind, "text": r.Text})
			}
			for _, img := range r.Images {
				blocks = append(blocks, imageBlocks(p, img)...)
			}
			msgs = append(msgs, object{"role": "user", "content": blocks})
			continue
		}
		switch p {
		case "chat":
			m := object{"role": r.Role, "content": r.Text}
			if r.ReasoningText != "" {
				m["reasoning_content"] = r.ReasoningText
			}
			if r.Role == "tool" {
				m["tool_call_id"] = r.CallID
			}
			if len(r.Calls) > 0 {
				var calls []any
				for _, c := range r.Calls {
					calls = append(calls, object{"type": "function", "id": c.ID, "function": object{"name": "lua", "arguments": c.Arguments}})
				}
				m["tool_calls"] = calls
			}
			msgs = append(msgs, m)
		case "responses":
			for _, reason := range r.Reasoning {
				msgs = append(msgs, reason)
			}
			if r.Role == "tool" {
				msgs = append(msgs, object{"type": "function_call_output", "call_id": r.CallID, "output": r.Text})
			} else if r.Text != "" || !tools {
				msgs = append(msgs, object{"role": r.Role, "content": r.Text})
			}
			for _, c := range r.Calls {
				msgs = append(msgs, object{"type": "function_call", "name": "lua", "arguments": c.Arguments, "call_id": c.ID})
			}
		case "messages":
			role := r.Role
			var blocks []any
			for _, reason := range r.Reasoning {
				blocks = append(blocks, reason)
			}
			if role == "tool" {
				role = "user"
				content := []any{object{"type": "text", "text": r.Text}}
				for _, img := range r.Images {
					content = append(content, imageBlocks(p, img)...)
				}
				blocks = append(blocks, object{"type": "tool_result", "tool_use_id": r.CallID, "content": content})
			} else if r.Text != "" || !tools {
				blocks = append(blocks, object{"type": "text", "text": r.Text})
			}
			for _, c := range r.Calls {
				blocks = append(blocks, object{"type": "tool_use", "id": c.ID, "name": "lua", "input": json.RawMessage(c.Arguments)})
			}
			msgs = append(msgs, object{"role": role, "content": blocks})
		}
		if p != "messages" && len(r.Images) > 0 {
			for _, img := range r.Images {
				pendingImages = append(pendingImages, imageBlocks(p, img)...)
			}
		}
		// Chat requires all tool messages to directly follow the assistant calls.
		if len(pendingImages) > 0 && (index+1 == len(history) || history[index+1].Role != "tool") {
			msgs = append(msgs, object{"role": "user", "content": pendingImages})
			pendingImages = nil
		}
	}
	if p == "responses" {
		body["input"] = msgs
	} else {
		body["messages"] = msgs
	}
	return body
}

type stream struct {
	streamingTool bool
	record        Record
	usage         Usage
	text          strings.Builder
	calls         map[int]*Call
	thinking      object
	done          bool
	emit          func(string, string)
}

func (s *stream) delta(text string) {
	if text != "" {
		s.text.WriteString(text)
		s.emit("text.delta", text)
	}
}
func (s *stream) call(index int, id, name, args string) error {
	if name != "" && name != "lua" {
		return fmt.Errorf("unexpected tool %q", name)
	}
	s.startTool()
	c := s.calls[index]
	if c == nil {
		c = &Call{}
		s.calls[index] = c
	}
	if id != "" {
		c.ID = id
	}
	c.Arguments += args
	return nil
}
func (s *stream) toolDelta(args string) {
	s.startTool()
	if args != "" {
		s.emit("tool.delta", args)
	}
}
func (s *stream) startTool() {
	if !s.streamingTool {
		s.streamingTool = true
		s.emit("tool.streaming", "lua")
	}
}
func (s *stream) consume(v object) error {
	if v["error"] != nil {
		return providerFailure(v)
	}
	u := obj(v["usage"])
	if u["prompt_tokens"] != nil {
		s.usage = Usage{Input: number(u["prompt_tokens"]), Output: number(u["completion_tokens"])}
		s.cache(obj(u["prompt_tokens_details"])["cached_tokens"])
	}
	for _, choice := range items(v["choices"]) {
		ch := obj(choice)
		d := obj(ch["delta"])
		if d == nil && ch["message"] != nil {
			d = obj(ch["message"])
			s.done = true
		}
		s.delta(str(d["content"]))
		if t := str(d["reasoning_content"]); t != "" {
			s.record.ReasoningText += t
			s.emit("reasoning.delta", t)
		}
		for pos, raw := range items(d["tool_calls"]) {
			c := obj(raw)
			if c["index"] != nil {
				pos = number(c["index"])
			}
			f := obj(c["function"])
			s.toolDelta(str(f["arguments"]))
			if err := s.call(pos, str(c["id"]), str(f["name"]), str(f["arguments"])); err != nil {
				return err
			}
		}
		if reason := str(ch["finish_reason"]); reason == "length" || reason == "content_filter" {
			return fmt.Errorf("response stopped: %s", reason)
		}
		if ch["finish_reason"] != nil {
			s.done = true
		}
	}
	index := number(v["index"])
	switch v["type"] {
	case "response.output_text.delta":
		s.delta(str(v["delta"]))
	case "response.reasoning_summary_text.delta":
		s.emit("reasoning.delta", str(v["delta"]))
	case "response.output_item.added":
		if obj(v["item"])["type"] == "function_call" {
			s.startTool()
		}
	case "response.function_call_arguments.delta":
		s.toolDelta(str(v["delta"]))
	case "response.output_item.done":
		c := obj(v["item"])
		if c["type"] == "function_call" {
			return s.call(number(v["output_index"]), str(c["call_id"]), str(c["name"]), str(c["arguments"]))
		}
		if c["type"] == "reasoning" {
			s.record.Reasoning = append(s.record.Reasoning, json.RawMessage(encoded(c)))
		}
	case "response.completed":
		u = obj(obj(v["response"])["usage"])
		s.usage = Usage{Input: number(u["input_tokens"]), Output: number(u["output_tokens"])}
		s.cache(obj(u["input_tokens_details"])["cached_tokens"])
		s.done = true
	case "response.failed", "response.incomplete", "error":
		return providerFailure(v)
	case "message_start":
		u = obj(obj(v["message"])["usage"])
		s.usage.CacheWrite = number(u["cache_creation_input_tokens"])
		s.usage.Input = number(u["input_tokens"]) + number(u["cache_read_input_tokens"]) + s.usage.CacheWrite
		s.cache(u["cache_read_input_tokens"])
	case "content_block_start":
		c := obj(v["content_block"])
		switch c["type"] {
		case "tool_use":
			return s.call(index, str(c["id"]), str(c["name"]), "")
		case "thinking", "redacted_thinking":
			s.thinking = c
		case "text":
			s.delta(str(c["text"]))
		}
	case "content_block_delta":
		d := obj(v["delta"])
		switch d["type"] {
		case "input_json_delta":
			s.toolDelta(str(d["partial_json"]))
			return s.call(index, "", "", str(d["partial_json"]))
		case "text_delta":
			s.delta(str(d["text"]))
		case "thinking_delta", "signature_delta":
			if s.thinking != nil {
				for _, k := range []string{"thinking", "signature"} {
					if t := str(d[k]); t != "" {
						s.thinking[k] = str(s.thinking[k]) + t
						if k == "thinking" {
							s.record.ReasoningText += t
							s.emit("reasoning.delta", t)
						}
					}
				}
			}
		}
	case "content_block_stop":
		if s.thinking != nil {
			s.record.Reasoning = append(s.record.Reasoning, json.RawMessage(encoded(s.thinking)))
			s.thinking = nil
		}
	case "message_delta":
		if obj(v["delta"])["stop_reason"] == "max_tokens" {
			return fmt.Errorf("message reached output limit")
		}
		s.usage.Output = number(u["output_tokens"])
	case "message_stop":
		s.done = true
	}
	return nil
}

func (s *stream) cache(n any) {
	if n != nil {
		s.usage.Cached = number(n)
		s.usage.CacheBase = s.usage.Input
	}
}
