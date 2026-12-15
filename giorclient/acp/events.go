package acp

import (
	"encoding/json"
	"fmt"
	g "github.com/ethanhamilthon/gior/giorlib"
	"strings"
)

type stream struct {
	emit    func(object) error
	id      string
	seq     int
	code    string
	content []object
}

func content(text string) object {
	return object{"type": "content", "content": object{"type": "text", "text": text}}
}
func (s *stream) start(id, args string) error {
	var input struct{ Code string }
	if json.Unmarshal([]byte(args), &input) != nil {
		input.Code = args
	}
	s.seq++
	s.code = input.Code
	s.id = fmt.Sprintf("%s-%d", id, s.seq)
	s.content = []object{content("```lua\n" + input.Code + "\n```")}
	return s.emit(s.toolUpdate("tool_call", "in_progress"))
}

// Some clients render only the last update and read execute input as a command.
func (s *stream) toolUpdate(kind, status string) object {
	return object{"sessionUpdate": kind, "toolCallId": s.id, "title": "Lua", "kind": "execute", "status": status,
		"rawInput": object{"code": s.code, "command": s.code}, "content": s.content}
}
func (s *stream) finish(text string) error {
	if s.id == "" {
		return nil
	}
	status := "completed"
	if strings.HasPrefix(text, "Lua error:") || strings.Contains(text, "\nLua error:") {
		status = "failed"
	}
	if text != "" {
		s.content = append(s.content, content(text))
	}
	update := s.toolUpdate("tool_call_update", status)
	update["rawOutput"] = text
	err := s.emit(update)
	s.code = ""
	s.content = nil
	s.id = ""
	return err
}
func (s *stream) event(ev g.Event) error {
	switch ev.Kind {
	case "text.delta":
		return s.emit(chunk("agent_message_chunk", ev.Text))
	case "reasoning.delta":
		return s.emit(chunk("agent_thought_chunk", ev.Text))
	case "tool.started":
		return s.start(ev.TurnID, ev.Text)
	case "file.changed":
		var diff object
		if s.id != "" && json.Unmarshal([]byte(ev.Text), &diff) == nil {
			diff["type"] = "diff"
			s.content = append(s.content, diff)
		}
	case "tool.finished":
		return s.finish(ev.Text)
	}
	return nil
}
func (s *stream) replay(records []g.Record) error {
	calls := map[string]string{}
	for _, r := range records {
		switch r.Role {
		case "user", "assistant":
			kind := "agent_message_chunk"
			if r.Role == "user" {
				kind = "user_message_chunk"
			}
			if r.Text != "" {
				if err := s.emit(chunk(kind, r.Text)); err != nil {
					return err
				}
			}
			for _, img := range r.Images {
				if !img.Dropped && img.Data != "" {
					if err := s.emit(object{"sessionUpdate": kind, "content": object{"type": "image", "data": img.Data, "mimeType": img.MIME}}); err != nil {
						return err
					}
				}
			}
			for _, call := range r.Calls {
				calls[call.ID] = call.Arguments
			}
		case "tool":
			if args, ok := calls[r.CallID]; ok {
				if err := s.start(r.ID, args); err != nil {
					return err
				}
				if err := s.finish(r.Text); err != nil {
					return err
				}
				delete(calls, r.CallID)
			}
		}
	}
	return nil
}
