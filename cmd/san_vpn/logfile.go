package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// The Windows service writes its log to a file in its folder, as nothing
// else would keep it: logs/san_vpn.log, moved to san_vpn.log.1 (and .1 to
// .2) when it grows past logMax. Linux services log to the journal instead.
const (
	logName = "san_vpn.log"
	logMax  = 5 << 20
	logKeep = 2 // older files kept beside the current one
)

// rotatingLog is an io.Writer onto dir/logName that rotates by size.
type rotatingLog struct {
	mu   sync.Mutex
	dir  string
	max  int64
	f    *os.File
	size int64
}

func openLog(dir string, max int64) (*rotatingLog, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	l := &rotatingLog{dir: dir, max: max}
	return l, l.open()
}

func (l *rotatingLog) open() error {
	f, err := os.OpenFile(filepath.Join(l.dir, logName), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	l.f, l.size = f, fi.Size()
	return nil
}

func (l *rotatingLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return 0, os.ErrClosed
	}
	if l.size > 0 && l.size+int64(len(p)) > l.max {
		l.rotate()
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

// rotate shifts san_vpn.log to .1, .1 to .2, and so on, dropping the oldest.
// A failure keeps writing to the file it has, so the log is never lost; the
// next write tries again.
func (l *rotatingLog) rotate() {
	base := filepath.Join(l.dir, logName)
	_ = l.f.Close()
	_ = os.Remove(fmt.Sprintf("%s.%d", base, logKeep))
	for i := logKeep - 1; i >= 1; i-- {
		_ = renameRetry(fmt.Sprintf("%s.%d", base, i), fmt.Sprintf("%s.%d", base, i+1))
	}
	_ = renameRetry(base, base+".1")
	if err := l.open(); err != nil {
		l.f = nil
	}
}

// renameRetry renames, retrying for a moment: on Windows a reader (service
// logs -f) holding the file open briefly blocks it.
func renameRetry(from, to string) error {
	var err error
	for range 20 {
		if err = os.Rename(from, to); err == nil || os.IsNotExist(err) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
	return err
}

func (l *rotatingLog) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}

// tailLog writes the last lines of dir/logName to w and, with follow, keeps
// writing what is added -- across rotations -- until ctx ends.
func tailLog(ctx context.Context, dir string, lines int, follow bool, w io.Writer, every time.Duration) error {
	path := filepath.Join(dir, logName)
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) && follow {
			b = nil
		} else if os.IsNotExist(err) {
			return fmt.Errorf("no log yet at %s: the service has not run", path)
		} else {
			return err
		}
	}
	if _, err := w.Write(lastLines(b, lines)); err != nil {
		return err
	}
	if !follow {
		return nil
	}
	off := int64(len(b))
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		fi, err := os.Stat(path)
		if err != nil {
			continue
		}
		if fi.Size() < off {
			off = 0 // rotated: the new file starts over
		}
		if fi.Size() == off {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		if _, err := f.Seek(off, io.SeekStart); err == nil {
			n, _ := io.Copy(w, f)
			off += n
		}
		_ = f.Close()
	}
}

// lastLines is the end of b holding its last n lines.
func lastLines(b []byte, n int) []byte {
	if n <= 0 {
		return nil
	}
	end := len(b)
	if end > 0 && b[end-1] == '\n' {
		end--
	}
	i := end
	for ; n > 0; n-- {
		j := bytes.LastIndexByte(b[:i], '\n')
		if j < 0 {
			return b
		}
		i = j
	}
	return b[i+1:]
}
