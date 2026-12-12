package main

import (
	"fmt"

	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

type choice struct{ label, value string }
type picker struct {
	title, command, query string
	all, matches          []choice
	index                 int
}

func (m *ui) choose(title, command string, all []choice) any {
	if len(all) == 0 {
		return line("No " + title)
	}
	p := &picker{title: title, command: command, all: all}
	p.filter()
	m.pick = p
	return nil
}
func (p *picker) filter() {
	p.index = 0
	p.matches = nil
	q := strings.ToLower(p.query)
	for _, v := range p.all {
		if strings.Contains(strings.ToLower(v.label), q) {
			p.matches = append(p.matches, v)
		}
	}
}
func (m *ui) selection(k key) any {
	p := m.pick
	switch k.name {
	case "esc", "ctrl+c":
		m.request++
		m.pick = nil
	case "up", "ctrl+p":
		p.move(-1)
	case "down", "ctrl+n":
		p.move(1)
	case "enter":
		if len(p.matches) == 0 {
			return nil
		}
		selected := p.matches[p.index].value
		m.pick = nil
		if p.command == "@" {
			if strings.ContainsAny(selected, " \t\n") {
				selected = fmt.Sprintf("%q", selected)
			}
			m.input.InsertString("@" + selected + " ")
			return nil
		}
		cmd, err := m.submit(p.command + " " + selected)
		if err != nil {
			return line(err.Error())
		}
		return cmd
	case "backspace":
		_, n := utf8.DecodeLastRuneInString(p.query)
		p.query = p.query[:len(p.query)-n]
		p.filter()
	default:
		if len(k.text) > 0 {
			p.query += inline(clean(k.text))
			p.filter()
		}
	}
	return nil
}

type fileChoices struct {
	token   uint64
	choices []choice
	err     error
}

func (m *ui) files() any {
	m.pick = &picker{command: "@", title: "files"}
	m.request++
	token := m.request
	root := m.a.Info().CWD
	ctx := m.ctx
	agent := m.a
	busy := m.busy
	return func() any {
		var all []choice
		if !busy {
			paths, err := agent.Pick(ctx)
			if err == nil {
				for k, path := range paths {
					all = append(all, choice{k + " · " + path, path})
				}
			}
		}
		sort.Slice(all, func(i, j int) bool { return all[i].label < all[j].label })
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				if path == root {
					return err
				}
				return nil
			}
			if d.IsDir() {
				if path != root {
					switch d.Name() {
					case ".git", "node_modules", "target", ".venv", "vendor":
						return filepath.SkipDir
					}
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err == nil {
				all = append(all, choice{rel, rel})
			}
			if len(all) >= 20000 {
				return filepath.SkipAll
			}
			return nil
		})
		return fileChoices{token, all, err}
	}
}
