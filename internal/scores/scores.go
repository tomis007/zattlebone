// Package scores keeps the high score table on disk.
package scores

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Entry is one line of the high score table.
type Entry struct {
	Name   string    `json:"name"`
	Points int       `json:"points"`
	When   time.Time `json:"when"`
	Key    string    `json:"key,omitempty"` // SSH key fingerprint, if they had one
}

// Store keeps the high scores in a JSON file.
type Store struct {
	Moved  string     // where Open put a file it could not read
	saving sync.Mutex // held while writing the file
	mu     sync.Mutex
	path   string
	dirty  bool
	data   struct {
		Scores  []Entry            `json:"scores"`
		Records map[string]*Record `json:"records,omitempty"` // by SSH key fingerprint
	}
}

// Record is everything someone has done, over all their visits.
type Record struct {
	Name     string    `json:"name"` // the last one used
	Tank     string    `json:"tank"` // likewise
	Rounds   int       `json:"rounds"`
	Wins     int       `json:"wins"`
	Kills    int       `json:"kills"`
	Deaths   int       `json:"deaths"`
	Shots    int       `json:"shots"`
	Hits     int       `json:"hits"`
	Captures int       `json:"captures"`
	Best     int       `json:"best"`    // points in one round
	Streak   int       `json:"streak"`  // most kills in one life
	Longest  int       `json:"longest"` // kill, in units
	Last     time.Time `json:"last"`

	KillsWith map[string]int `json:"-"` // each tank, in a round that is being added

	Day     string `json:"day,omitempty"`     // of the last daily challenge played
	Done    int    `json:"done,omitempty"`    // of it
	Dailies int    `json:"dailies,omitempty"` // challenges completed, ever
}

const (
	maxScores  = 10
	maxRecords = 5000 // keys cost nothing to make, so the least of the records go
)

// Open reads the file, or starts empty if there is none. A damaged file is moved
// aside, and does not keep the game from starting.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	if err == nil {
		if json.Unmarshal(b, &s.data) != nil {
			s = &Store{path: path, Moved: path + ".damaged-" + time.Now().UTC().Format("20060102-150405")}
			err = os.Rename(path, s.Moved)
		}
	} else if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return s, err
}

// Save writes the file if anything changed, replacing it in one step. The disk
// is not touched under mu, because the game waits on that lock.
func (s *Store) Save() (err error) {
	s.saving.Lock()
	defer s.saving.Unlock()
	s.mu.Lock()
	if !s.dirty {
		s.mu.Unlock()
		return nil
	}
	b, err := json.MarshalIndent(s.data, "", "  ")
	s.dirty = false
	s.mu.Unlock()
	defer func() {
		if err != nil { // try again next time
			s.mu.Lock()
			s.dirty = true
			s.mu.Unlock()
		}
	}()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	if err := write(s.path+".tmp", b); err != nil {
		return err
	}
	return os.Rename(s.path+".tmp", s.path)
}

// write also waits until the disk has it. Otherwise a crash soon after the
// renaming could leave an empty file.
func write(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Sync(), f.Close())
}

// AddScore keeps each player's best round, top ten only. Players are told apart
// by their keys; those without one by name, among themselves.
func (s *Store) AddScore(key, name string, points int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := &s.data.Scores
	if i := slices.IndexFunc(*list, func(h Entry) bool { return h.Key == key && (key != "" || h.Name == name) }); i >= 0 {
		if (*list)[i].Points >= points {
			return
		}
		*list = slices.Delete(*list, i, i+1)
	}
	*list = append(*list, Entry{name, points, time.Now().UTC().Truncate(time.Second), key})
	slices.SortStableFunc(*list, func(a, b Entry) int { return b.Points - a.Points })
	if len(*list) > maxScores {
		*list = (*list)[:maxScores]
	}
	s.dirty = true
}

func (s *Store) Scores() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.data.Scores)
}

// AddResult adds one round to the record kept under a key. Rounds in which
// nothing happened do not count.
func (s *Store) AddResult(key string, r Record) {
	if key == "" || r.Shots == 0 && r.Deaths == 0 && r.Best == 0 && r.Wins == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.Records == nil {
		s.data.Records = map[string]*Record{}
	}
	have := s.data.Records[key]
	if have == nil {
		if len(s.data.Records) >= maxRecords {
			// The one with the least experience, and the oldest of equals.
			least := ""
			for k, o := range s.data.Records {
				if l := s.data.Records[least]; l == nil || o.Experience() < l.Experience() || o.Experience() == l.Experience() && o.Last.Before(l.Last) {
					least = k
				}
			}
			delete(s.data.Records, least)
		}
		have = &Record{}
		s.data.Records[key] = have
	}
	have.Name, have.Tank, have.Last = r.Name, r.Tank, time.Now().UTC().Truncate(time.Second)
	have.Rounds++
	have.Wins += r.Wins
	have.Kills += r.Kills
	have.Deaths += r.Deaths
	have.Shots += r.Shots
	have.Hits += r.Hits
	have.Captures += r.Captures
	have.Best = max(have.Best, r.Best)
	have.Streak, have.Longest = max(have.Streak, r.Streak), max(have.Longest, r.Longest)
	have.advance(r, time.Now())
	s.dirty = true
}

// Record returns what is kept under a key; nothing yet gives zeros.
func (s *Store) Record(key string) Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.data.Records[key]; r != nil {
		return *r
	}
	return Record{}
}
