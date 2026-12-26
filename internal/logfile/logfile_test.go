package logfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLogFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d", "log")
	for _, line := range []string{"one\n", "two\n"} { // reopening appends
		l, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		l.Write([]byte(line))
		l.Close()
	}
	l, _ := Open(path)
	l.max = 10
	l.Write([]byte("three\n"))
	l.Close()
	old, _ := os.ReadFile(path + ".1")
	now, _ := os.ReadFile(path)
	st, _ := os.Stat(path)
	if string(old) != "one\ntwo\n" || string(now) != "three\n" || st.Mode().Perm() != 0o600 {
		t.Errorf("old %q now %q mode %v", old, now, st.Mode())
	}
}

// If a new file cannot be made, the limit must still hold later on.
func TestFailedRotation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "d")
	path := filepath.Join(dir, "log")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.max = 10
	l.Write([]byte("one two\n"))
	openFile = func(string, int, os.FileMode) (*os.File, error) { return nil, os.ErrPermission }
	l.Write([]byte("three\n"))
	openFile = os.OpenFile
	l.Write([]byte("four\n"))
	old, _ := os.ReadFile(path + ".1")
	now, _ := os.ReadFile(path)
	if string(old) != "one two\nthree\n" || string(now) != "four\n" {
		t.Errorf("old %q now %q", old, now)
	}
}
