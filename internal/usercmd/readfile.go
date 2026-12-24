package usercmd

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/dop251/goja"
)

// maxRead is the largest file ctx.readFile reads: all of it is held in
// memory, and a third more as base64. Tests lower it.
var maxRead int64 = 256 << 20

// uint8s are bytes for a script: value makes them a Uint8Array.
type uint8s []byte

// readFile is ctx.readFile(file, encoding): what a file picked with
// sock.pickFile() holds, as a Uint8Array, or as text in "base64" or
// "utf8". It reads nothing else: the script never sees a path, so it
// reaches only the files you chose.
func (r *run) readFile(args []goja.Value) (task, error) {
	v := arg(args, 0)
	f, ok := v.Export().(*file)
	if !ok {
		return nil, errors.New("give a file from sock.pickFile()" + forgot(v))
	}
	enc := ""
	if e := arg(args, 1); !none(e) {
		enc = strings.ToLower(strings.ReplaceAll(e.String(), "-", ""))
		if enc != "base64" && enc != "utf8" {
			return nil, errors.New(`the encoding is "base64" or "utf8"`)
		}
	}
	ctx, name := r.ctx, f.Name
	return func(answer func(any, error)) {
		// Read off the UI goroutine: a file can be slow to come (a network
		// drive, a cloud folder's placeholder). One read at a time, so a
		// script's reads hold one file at a time, and none once it has ended.
		r.c.Do(func() func() {
			r.reading.Lock()
			v, err := readPicked(ctx, f, enc)
			r.reading.Unlock()
			if err != nil {
				err = fmt.Errorf("couldn't read %s: %w", name, err)
			}
			return func() { answer(v, err) }
		})
	}, nil
}

// readPicked reads the picked file f, as Uint8Array bytes or as text in
// enc, until ctx ends. A file that isn't the one picked any more (moved
// over, written to) is refused: the user chose what it was.
func readPicked(ctx context.Context, f *file, enc string) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, errStopped
	}
	fh, err := os.Open(f.a.Path)
	if err != nil {
		return nil, pathless(err)
	}
	defer fh.Close()
	fi, err := fh.Stat()
	if err != nil {
		return nil, pathless(err)
	}
	if p := f.picked; p == nil || !os.SameFile(p, fi) || p.Size() != fi.Size() || !p.ModTime().Equal(fi.ModTime()) {
		return nil, errors.New("it changed since it was picked")
	}
	data, err := io.ReadAll(io.LimitReader(ctxReader{ctx, fh}, maxRead+1))
	if err != nil {
		return nil, pathless(err)
	}
	if int64(len(data)) > maxRead {
		return nil, fmt.Errorf("it's over %d MB", maxRead>>20)
	}
	switch enc {
	case "base64":
		return base64.StdEncoding.EncodeToString(data), nil
	case "utf8":
		if !utf8.Valid(data) {
			return nil, errors.New("it isn't UTF-8 text")
		}
		return string(data), nil
	}
	return uint8s(data), nil
}

// pathless is err without the file's path, which is the app's to know,
// not the script's.
func pathless(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// ctxReader reads from r until ctx ends.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if c.ctx.Err() != nil {
		return 0, errStopped
	}
	return c.r.Read(p)
}
