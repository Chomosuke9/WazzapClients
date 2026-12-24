package usercmd

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"errors"
	"image"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	stdtime "time"

	"github.com/dop251/goja"

	"github.com/chomosuke9/wazzapclients/internal/photo"
)

// Programs, a web server, and other pieces of Node's that bots have
// (node/node.js).

// command is the program a script names: a file and its arguments, or, with
// no file, a line for the shell.
func (b *Bot) command(c goja.FunctionCall) (*exec.Cmd, context.CancelFunc) {
	r, name := b.r, c.Argument(0).String()
	vs, _ := items(c.Argument(1))
	var args []string
	for _, v := range vs {
		args = append(args, v.String())
	}
	if name == "" { // the shell's
		if name, args = "/bin/sh", append([]string{"-c"}, args...); runtime.GOOS == "windows" {
			name, args[0] = "cmd", "/c"
		}
	}
	opts := c.Argument(2).ToObject(r.vm)
	dir := b.o.Dir
	if s := opts.Get("cwd"); !none(s) && s.String() != "" {
		dir = b.path(s.String())
	}
	var env []string
	if e, ok := opts.Get("env").(*goja.Object); ok {
		for _, k := range e.Keys() {
			if v := e.Get(k); !none(v) {
				env = append(env, k+"="+v.String())
			}
		}
	}
	ctx, cancel := context.WithCancel(r.ctx)
	if t := opts.Get("timeout"); !none(t) && t.ToInteger() > 0 {
		ctx, cancel = context.WithTimeout(r.ctx, stdtime.Duration(t.ToInteger())*stdtime.Millisecond)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	hideWindow(cmd)
	cmd.Dir, cmd.Env = dir, env
	if in := bytesArg(opts.Get("input")); in != nil {
		cmd.Stdin = bytes.NewReader(in)
	}
	cmd.WaitDelay = stdtime.Second // a child of its own may hold its output
	return cmd, cancel
}

// output runs a program to its end.
func output(cmd *exec.Cmd) (any, error) {
	var out, bad bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &bad
	err := cmd.Run()
	var ex *exec.ExitError
	if err != nil && !errors.As(err, &ex) {
		return nil, err
	}
	return fields{"code", cmd.ProcessState.ExitCode(), "stdout", uint8s(out.Bytes()), "stderr", uint8s(bad.Bytes())}, nil
}

// spawn starts a program and tells a function what it writes, as it does,
// and how it ended: (name, value).
func (b *Bot) spawn(c goja.FunctionCall) any {
	r := b.r
	cmd, cancel := b.command(c)
	tell, _ := goja.AssertFunction(c.Argument(3))
	r.waiting++
	say := func(name string, v any, last bool) {
		b.post(func() {
			if last {
				r.waiting--
			}
			if _, err := tell(goja.Undefined(), r.vm.ToValue(name), r.value(v)); err != nil {
				panic(err)
			}
		})
	}
	in, err := cmd.StdinPipe()
	outs := map[string]io.Reader{}
	for name, pipe := range map[string]func() (io.ReadCloser, error){"stdout": cmd.StdoutPipe, "stderr": cmd.StderrPipe} {
		p, err1 := pipe()
		outs[name], err = p, errors.Join(err, err1)
	}
	if err == nil {
		err = cmd.Start()
	}
	h := r.vm.NewObject()
	set := r.setter(h)
	if err != nil {
		cancel()
		say("error", err.Error(), true)
		for _, name := range []string{"write", "end", "kill"} {
			set(name, func(goja.FunctionCall) any { return nil })
		}
		return h
	}
	// What it's given waits, off the script's goroutine: a program may read
	// slowly.
	give, ended := newInbox(), make(chan struct{})
	go func() {
		for {
			select {
			case <-give.signal:
				for _, f := range give.take() {
					f()
				}
			case <-ended:
				return
			}
		}
	}()
	set("write", func(c goja.FunctionCall) any {
		d := bytesArg(c.Argument(0))
		give.put(func() { _, _ = in.Write(d) })
		return nil
	})
	set("end", func(goja.FunctionCall) any { give.put(func() { _ = in.Close() }); return nil })
	set("kill", func(goja.FunctionCall) any { cancel(); return nil })
	_ = h.Set("pid", cmd.Process.Pid)
	read := make(chan struct{}, len(outs))
	for name, p := range outs {
		go func() {
			defer func() { read <- struct{}{} }()
			buf := make([]byte, 64<<10)
			for {
				n, err := p.Read(buf)
				if n > 0 {
					say(name, bytes.Clone(buf[:n]), false)
				}
				if err != nil {
					return
				}
			}
		}()
	}
	go func() {
		defer cancel()
		for range outs {
			<-read
		}
		_ = cmd.Wait()
		close(ended)
		say("exit", cmd.ProcessState.ExitCode(), true)
	}()
	return h
}

// serve listens for HTTP on a port and gives a function each request, with
// one to answer it: (request, answer). Another is told once it listens, or
// why it can't.
func (b *Bot) serve(c goja.FunctionCall) any {
	r := b.r
	on, _ := goja.AssertFunction(c.Argument(2))
	ready, _ := goja.AssertFunction(c.Argument(3))
	call := func(f goja.Callable, vs ...any) {
		b.post(func() {
			args := make([]goja.Value, len(vs))
			for i, v := range vs {
				args[i] = r.value(v)
			}
			if _, err := f(goja.Undefined(), args...); err != nil {
				panic(err)
			}
		})
	}
	type answer struct {
		status  int
		headers [][2]string
		body    []byte
	}
	srv := &http.Server{ReadHeaderTimeout: stdtime.Minute, Handler: http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		body, err := io.ReadAll(q.Body)
		if err != nil {
			return
		}
		heads := []any{[]any{"host", q.Host}}
		for k, vs := range q.Header {
			heads = append(heads, []any{k, strings.Join(vs, ", ")})
		}
		got := make(chan answer, 1)
		b.post(func() {
			reply := func(c goja.FunctionCall) goja.Value {
				select {
				case got <- answer{int(c.Argument(0).ToInteger()), pairs(c.Argument(1)), bytesArg(c.Argument(2))}:
				default: // answered already
				}
				return goja.Undefined()
			}
			_, err := on(goja.Undefined(), r.value(fields{"method", q.Method, "url", q.RequestURI, "headers", heads, "body", body, "from", hostOf(q.RemoteAddr)}), r.vm.ToValue(reply))
			if err != nil {
				panic(err)
			}
		})
		select {
		case a := <-got:
			for _, h := range a.headers {
				w.Header().Set(h[0], h[1])
			}
			w.WriteHeader(a.status)
			_, _ = w.Write(a.body)
		case <-q.Context().Done():
		case <-r.ctx.Done():
		}
	})}
	go func() {
		l, err := net.Listen("tcp", net.JoinHostPort(c.Argument(1).String(), strconv.FormatInt(c.Argument(0).ToInteger(), 10)))
		if err != nil {
			call(ready, err.Error())
			return
		}
		at := l.Addr().(*net.TCPAddr)
		call(ready, nil, fields{"port", at.Port, "address", at.IP.String(), "family", "IPv4"})
		stop := context.AfterFunc(r.ctx, func() { _ = srv.Close() })
		defer stop()
		_ = srv.Serve(l)
	}()
	h := r.vm.NewObject()
	r.setter(h)("close", func(goja.FunctionCall) any { go srv.Close(); return nil })
	return h
}

func hostOf(addr string) string {
	h, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return h
}

// zip compresses or expands data as one of zlib's functions.
func zip(how string, data []byte) ([]byte, error) {
	var out bytes.Buffer
	var w io.WriteCloser
	var in io.Reader
	var err error
	src := bytes.NewReader(data)
	switch how {
	case "gzip":
		w = gzip.NewWriter(&out)
	case "deflate":
		w = zlib.NewWriter(&out)
	case "deflateRaw":
		w, err = flate.NewWriter(&out, flate.DefaultCompression)
	case "gunzip":
		in, err = gzip.NewReader(src)
	case "inflate":
		in, err = zlib.NewReader(src)
	case "inflateRaw":
		in = flate.NewReader(src)
	case "unzip":
		if in, err = gzip.NewReader(src); err != nil {
			in, err = zlib.NewReader(bytes.NewReader(data))
		}
	}
	if err != nil {
		return nil, err
	}
	if in != nil {
		return io.ReadAll(in)
	}
	_, err = w.Write(data)
	err = errors.Join(err, w.Close())
	return out.Bytes(), err
}

// thumbnail is a small JPEG of a picture, as messages carry.
func thumbnail(data []byte) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	t, _, _, err := photo.Fit(img, 72)
	return t, err
}

// machine is this computer's processor and memory, as far as the system
// says without asking much: bots show them.
func machine() (cpu string, total int64) {
	if d, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		if _, s, ok := strings.Cut(string(d), "model name"); ok {
			s, _, _ = strings.Cut(s, "\n")
			cpu = strings.TrimLeft(s, "\t :")
		}
	}
	return cpu, procNumber("/proc/meminfo", "MemTotal:") * 1024
}

// idle is the memory nothing uses, and for how long the computer is on.
func idle() (free, up int64) {
	return procNumber("/proc/meminfo", "MemAvailable:") * 1024, procNumber("/proc/uptime", "")
}

func procNumber(file, after string) int64 {
	d, err := os.ReadFile(file)
	if err != nil {
		return 0
	}
	_, s, ok := strings.Cut(string(d), after)
	if f := strings.Fields(s); ok && len(f) > 0 {
		n, _ := strconv.ParseFloat(f[0], 64)
		return int64(n)
	}
	return 0
}

// nothing is a context that's over: for timers that never run.
func nothing() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx, cancel
}
