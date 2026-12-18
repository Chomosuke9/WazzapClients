package usercmd

import (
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
// memory, and a third more as base64.
const maxRead = 16 << 20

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
	path, name := f.a.Path, f.Name
	return func(answer func(any, error)) {
		// Read off the UI goroutine: a file can be slow to come (a network
		// drive, a cloud folder's placeholder).
		r.c.Do(func() func() {
			v, err := readPicked(path, enc)
			if err != nil {
				err = fmt.Errorf("couldn't read %s: %w", name, err)
			}
			return func() { answer(v, err) }
		})
	}, nil
}

// readPicked reads the file at path, as Uint8Array bytes or as text in
// enc.
func readPicked(path, enc string) (any, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, pathless(err)
	}
	defer fh.Close()
	data, err := io.ReadAll(io.LimitReader(fh, maxRead+1))
	if err != nil {
		return nil, pathless(err)
	}
	if len(data) > maxRead {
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
