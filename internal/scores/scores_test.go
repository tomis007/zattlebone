package scores

import (
	"path/filepath"
	"strconv"
	"testing"
)

func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x", "scores.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 12 {
		s.AddScore("", "P"+strconv.Itoa(i), 1000*(i+1))
	}
	s.AddScore("", "P5", 500) // worse than before
	s.AddScore("", "P5", 50000)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := s.Scores()
	if len(got) != 10 || got[0].Name != "P5" || got[0].Points != 50000 || got[9].Points != 3000 {
		t.Errorf("%+v", got)
	}
}

func TestRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scores.json")
	s, _ := Open(path)
	s.AddResult("k", Record{Name: "ANN", Kills: 3, Shots: 9, Hits: 4, Best: 3000, Wins: 1})
	s.AddResult("k", Record{Name: "ANNIE", Kills: 2, Deaths: 1, Shots: 5, Best: 2000})
	s.AddResult("k", Record{Name: "IDLE"}) // did nothing
	s.AddResult("", Record{Name: "NOKEY", Kills: 5, Shots: 9})
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	s, _ = Open(path)
	if r := s.Record("k"); r.Name != "ANNIE" || r.Rounds != 2 || r.Kills != 5 || r.Deaths != 1 || r.Shots != 14 || r.Hits != 4 || r.Best != 3000 || r.Wins != 1 {
		t.Errorf("%+v", r)
	}
	if len(s.data.Records) != 1 {
		t.Error("kept a record without a key")
	}
	for i := range maxRecords + 5 {
		s.AddResult(strconv.Itoa(i), Record{Shots: 1})
	}
	if s.Record("k").Kills != 5 {
		t.Error("throwaway keys pushed out a real player")
	}
	if len(s.data.Records) != maxRecords {
		t.Error("records grow without limit:", len(s.data.Records))
	}
}
