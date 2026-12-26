package scores

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDamagedFileIsMovedAside(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scores.json")
	for _, bad := range []string{"", `{"scores":[{"name":"ANN","poi`} {
		os.WriteFile(path, []byte(bad), 0o600)
		s, err := Open(path)
		if err != nil || len(s.Scores()) != 0 {
			t.Fatal(err, s)
		}
		if kept, _ := os.ReadFile(s.Moved); s.Moved == "" || string(kept) != bad {
			t.Errorf("moved to %q with %q", s.Moved, kept)
		}
		s.AddScore("", "ANN", 5)
		if err := s.Save(); err != nil {
			t.Fatal(err)
		}
		if s, err = Open(path); err != nil || s.Moved != "" || len(s.Scores()) != 1 {
			t.Error("not usable afterwards", err)
		}
	}
}

func TestScoresBelongToKeys(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "scores.json"))
	s.AddScore("a", "BOB", 100)
	s.AddScore("b", "BOB", 200) // someone else
	s.AddScore("", "BOB", 300)  // and another
	s.AddScore("a", "ROB", 150) // the first, renamed
	s.AddScore("a", "ROB", 50)  // worse
	s.AddScore("", "BOB", 400)
	got := s.Scores()
	if len(got) != 3 || got[0].Points != 400 || got[1].Points != 200 || got[2].Name != "ROB" || got[2].Points != 150 {
		t.Errorf("%+v", got)
	}
}
