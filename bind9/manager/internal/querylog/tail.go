package querylog

import (
	"bytes"
	"io"
	"os"
)

// tailer follows a file that named rotates by renaming: when the path points
// at a new file, the old one is drained before switching.
type tailer struct {
	path    string
	f       *os.File
	partial []byte
	started bool
}

// poll reads every complete line appended since the last call.
func (t *tailer) poll(emit func(string)) {
	if t.f == nil {
		first := !t.started
		t.started = true
		f, err := os.Open(t.path)
		if err != nil {
			return // a file created later is read from the start
		}
		if first {
			// Skip what was logged before the manager started.
			if _, err := f.Seek(0, io.SeekEnd); err != nil {
				f.Close()
				return
			}
		}
		t.f = f
	}
	t.drain(emit)

	cur, err := os.Stat(t.path)
	if err != nil {
		return // rotated and not yet recreated
	}
	open, err := t.f.Stat()
	if err != nil {
		return
	}
	pos, _ := t.f.Seek(0, io.SeekCurrent)
	switch {
	case !os.SameFile(cur, open):
		t.f.Close()
		t.f, t.partial = nil, nil
		if f, err := os.Open(t.path); err == nil {
			t.f = f
			t.drain(emit)
		}
	case cur.Size() < pos:
		if _, err := t.f.Seek(0, io.SeekStart); err == nil {
			t.partial = nil
			t.drain(emit)
		}
	}
}

func (t *tailer) drain(emit func(string)) {
	buf := make([]byte, 64*1024)
	for {
		n, err := t.f.Read(buf)
		if n > 0 {
			data := append(t.partial, buf[:n]...)
			for {
				i := bytes.IndexByte(data, '\n')
				if i < 0 {
					break
				}
				emit(string(data[:i]))
				data = data[i+1:]
			}
			t.partial = append([]byte(nil), data...)
		}
		if err != nil || n == 0 {
			return
		}
	}
}

func (t *tailer) close() {
	if t.f != nil {
		t.f.Close()
		t.f = nil
	}
}
