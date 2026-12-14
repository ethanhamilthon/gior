//go:build pasteboard

package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os/exec"
	"testing"
)

// Opt in with -tags pasteboard on a Mac with an active GUI session.
// Never touch the user's clipboard.
func TestPrivatePasteboard(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"text", "png", "tiff", "jpeg"} {
		t.Run(kind, func(t *testing.T) {
			js := pasteboardPNG + `
 const board=$.NSPasteboard.pasteboardWithUniqueName
 try {
 const kind='` + kind + `'
 const source=$.NSData.alloc.initWithBase64EncodedStringOptions($('` + base64.StdEncoding.EncodeToString(buf.Bytes()) + `'),0)
 board.setStringForType($('/a/filename.png'),$('public.utf8-plain-text'))
 if(kind==='png') board.setDataForType(source,$('public.png'))
 if(kind==='tiff') board.setDataForType($.NSBitmapImageRep.alloc.initWithData(source).TIFFRepresentation,$('public.tiff'))
 if(kind==='jpeg') board.setDataForType($.NSBitmapImageRep.alloc.initWithData(source).representationUsingTypeProperties($.NSBitmapImageFileTypeJPEG,$({})), $('public.jpeg'))
 imageFrom(board)
 } finally {board.releaseGlobally}`
			out, err := exec.CommandContext(t.Context(), "/usr/bin/osascript", "-l", "JavaScript", "-e", js).Output()
			if err != nil {
				t.Fatal(err)
			}
			if kind == "text" {
				if len(out) != 0 {
					t.Fatal("path interpreted as image")
				}
				return
			}
			got, err := png.Decode(bytes.NewReader(out))
			if err != nil || got.Bounds() != image.Rect(0, 0, 8, 4) {
				t.Fatal(err, got)
			}
		})
	}
}
