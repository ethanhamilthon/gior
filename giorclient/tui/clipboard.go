package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// Read image representations only, not file URLs or path-like strings.
// AppKit converts TIFF (including screenshots) and JPEG to PNG.
const pasteboardPNG = `ObjC.import('AppKit')
function imageFrom(board) {
 const types = $('public.png public.tiff public.jpeg'.split(' '))
 const type = board.availableTypeFromArray(types)
 if (!type.js) return
 let data = board.dataForType(type)
 if (type.js !== 'public.png') {
   const bitmap = $.NSBitmapImageRep.alloc.initWithData(data)
   data = bitmap.representationUsingTypeProperties($.NSBitmapImageFileTypePNG, $({}))
 }
 if (!data.length) throw Error('Empty clipboard image')
 $.NSFileHandle.fileHandleWithStandardOutput.writeData(data)
}`

func clipboardPNG(ctx context.Context) ([]byte, error) {
	if runtime.GOOS != "darwin" {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", pasteboardPNG+"\nimageFrom($.NSPasteboard.generalPasteboard)").Output()
}

type imageStore struct {
	dir   string
	count int
}

func (s *imageStore) save(data []byte) (string, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	if cfg.Width > 40_000_000/cfg.Height {
		return "", errors.New("clipboard image exceeds 40 megapixels")
	}
	if _, err = png.Decode(bytes.NewReader(data)); err != nil {
		return "", err
	}
	if s.dir == "" {
		s.dir, err = os.MkdirTemp("/var/tmp", "gior-*")
		if err != nil {
			return "", err
		}
	}
	path := filepath.Join(s.dir, fmt.Sprintf("image-%d.png", s.count+1))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
		return "", err
	}
	s.count++
	return path, nil
}
func (m *ui) paste(image func(context.Context) ([]byte, error), text func() (string, error)) any {
	data, err := image(m.ctx)
	if err != nil {
		return m.palette().line("Clipboard image: " + err.Error())
	}
	if len(data) == 0 {
		s, err := text()
		if err != nil {
			return m.palette().line(err.Error())
		}
		m.input.InsertString(s)
		return nil
	}
	path, err := m.images.save(data)
	if err != nil {
		return m.palette().line("Clipboard image: " + err.Error())
	}
	m.input.InsertMention(filepath.Base(path), path)
	m.input.InsertString(" ")
	return nil
}
