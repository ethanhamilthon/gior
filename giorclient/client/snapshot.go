package client

import (
	"bytes"
	"io"
	"os"
	"unicode/utf8"
)

// Never read a device or an unbounded file for display statistics.
func SnapshotFile(path string) (string, bool) {
	const limit = 4 << 20
	fi, err := os.Stat(path)
	if err != nil {
		return "", os.IsNotExist(err)
	}
	if !fi.Mode().IsRegular() || fi.Size() > limit {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(b) > limit || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return "", false
	}
	return string(b), true
}
