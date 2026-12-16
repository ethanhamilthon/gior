package tui

import (
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type choice struct{ label, value string }
type picker struct {
	title, command, query         string
	all, matches                  []choice
	index                         int
	firstRow, firstIndex, visible int
	dir                           string
	dirs                          map[choice]bool
}

func (m *ui) choose(title, command string, all []choice) any {
	if len(all) == 0 {
		return m.palette().line("No " + title)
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
	case "tab":
		if len(p.matches) > 0 && p.dirs[p.matches[p.index]] {
			return m.browse(p.matches[p.index].value)
		}
	case "enter":
		if len(p.matches) == 0 {
			return nil
		}
		selected := p.matches[p.index].value
		m.pick = nil
		if p.command == "trust" {
			yes := selected == "yes"
			return m.reload(&yes)
		}
		if p.command == "@" {
			item := p.matches[p.index]
			label := item.label
			path := selected
			if !filepath.IsAbs(path) {
				path = filepath.Join(m.a.Info().CWD, path)
			}
			if strings.HasSuffix(selected, "/") && !strings.HasSuffix(path, "/") {
				path += "/"
			}
			m.input.InsertMention(label, path)
			m.input.InsertString(" ")
			return nil
		}
		cmd, err := m.submit(p.command + " " + selected)
		if err != nil {
			return m.palette().line(err.Error())
		}
		return cmd
	case "backspace":
		if p.dir != "" && p.query == "" {
			parent := filepath.Dir(filepath.Clean(p.dir))
			if parent == "." {
				parent = ""
			} else {
				parent += "/"
			}
			return m.browse(parent)
		}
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

type mentionChoices struct {
	token   uint64
	choices []choice
	dirs    map[choice]bool
	err     error
}

func (m *ui) mentions() any { return m.browse("") }
func (m *ui) browse(dir string) any {
	m.pick = &picker{command: "@", title: "mentions", dir: dir}
	m.request++
	token, agent := m.request, m.a
	root := agent.Info().CWD
	return func() any {
		entries, err := os.ReadDir(filepath.Join(root, dir))
		res := mentionChoices{token: token, dirs: make(map[choice]bool), err: err}
		if err != nil {
			return res
		}
		var files []choice
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() {
				c := choice{name + "/", dir + name + "/"}
				res.dirs[c] = true
				res.choices = append(res.choices, c)
			} else {
				files = append(files, choice{name, dir + name})
			}
		}
		res.choices = append(res.choices, files...)
		return res
	}
}
