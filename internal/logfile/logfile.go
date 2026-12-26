// Package logfile is an append-only log that limits its own size.
package logfile

import (
	"os"
	"path/filepath"
	"sync"
)

const maxLogSize = 100 << 20

var openFile = os.OpenFile // tests make it fail

// File appends to a file. When it grows past maxLogSize it is renamed to
// path.1, replacing any older one, and a new file is started.
type File struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

// Open appends to the file at path, creating it if needed.
func Open(path string) (*File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	l := &File{path: path, max: maxLogSize}
	return l, l.open()
}

func (l *File) open() error {
	// Addresses are personal data, so only the owner can read the file.
	f, err := openFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.f, l.size = f, st.Size()
	return nil
}

func (l *File) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.size > 0 && l.size+int64(len(b)) > l.max {
		// If either step fails, keep writing to the file we have.
		if err := os.Rename(l.path, l.path+".1"); err == nil {
			old := l.f
			if l.open() == nil {
				old.Close()
			} else {
				os.Rename(l.path+".1", l.path) // to try again next time
			}
		}
	}
	n, err := l.f.Write(b)
	l.size += int64(n)
	return n, err
}

func (l *File) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f.Close()
}
