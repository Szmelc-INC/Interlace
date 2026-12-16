// Package history keeps every job Interlace ran, for every provider.
//
// On-disk layout (frozen): one JSON object per line in
// $XDG_DATA_HOME/interlace/history.jsonl, oldest first. Each record is
// written with one O_APPEND write, so concurrent runs never interleave
// within a line on local filesystems.
package history

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Record is one finished (or failed) job.
type Record struct {
	ID       string        `json:"id"`
	Time     time.Time     `json:"time"`
	Recipe   string        `json:"recipe"`
	Group    string        `json:"group,omitempty"`
	Runner   string        `json:"runner,omitempty"`
	Input    string        `json:"input"`
	Target   string        `json:"target,omitempty"`
	Kind     string        `json:"kind,omitempty"`
	Question string        `json:"question,omitempty"`
	Provider string        `json:"provider,omitempty"`
	Driver   string        `json:"driver,omitempty"`
	Session  string        `json:"session,omitempty"`
	Chars    int           `json:"chars,omitempty"` // prompt size
	Elapsed  time.Duration `json:"elapsed_ns,omitempty"`
	Answer   string        `json:"answer,omitempty"`
	Error    string        `json:"error,omitempty"`
	Saved    string        `json:"saved,omitempty"` // wiki file, when stored
}

// OK reports whether the job produced an answer.
func (r Record) OK() bool { return r.Error == "" }

// Title is a one-line description for lists.
func (r Record) Title() string {
	t := r.Question
	if t == "" {
		t = r.Recipe + " " + r.Target
	}
	t = strings.Join(strings.Fields(t), " ")
	return t
}

// Filter selects records. Zero values match everything.
type Filter struct {
	Recipe string
	Target string // substring of target or input
	Query  string // case-insensitive substring of question or answer
	Limit  int    // newest N (0: all)
	Failed bool   // only failed jobs
}

// Store is a history file.
type Store struct{ Path string }

// Open returns the store at path (the file is created on first Append).
func Open(path string) *Store { return &Store{Path: path} }

// NewID returns a sortable, unique record id: yyyymmdd-hhmmss-xxxx.
func NewID(t time.Time) string {
	b := make([]byte, 2)
	_, _ = rand.Read(b)
	return t.Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

// Append adds a record, filling ID and Time when empty.
func (s *Store) Append(r Record) (Record, error) {
	if r.Time.IsZero() {
		r.Time = time.Now()
	}
	if r.ID == "" {
		r.ID = NewID(r.Time)
	}
	line, err := json.Marshal(r)
	if err != nil {
		return r, err
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return r, err
	}
	f, err := os.OpenFile(s.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return r, err
	}
	_, werr := f.Write(append(line, '\n'))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return r, werr
}

// List returns matching records, newest first. Broken lines are skipped.
func (s *Store) List(f Filter) ([]Record, error) {
	all, err := s.read()
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(f.Query)
	var out []Record
	for i := len(all) - 1; i >= 0; i-- {
		r := all[i]
		switch {
		case f.Recipe != "" && r.Recipe != f.Recipe:
			continue
		case f.Target != "" && !strings.Contains(r.Target+" "+r.Input, f.Target):
			continue
		case f.Failed && r.OK():
			continue
		case q != "" && !strings.Contains(strings.ToLower(r.Question+"\n"+r.Answer), q):
			continue
		}
		out = append(out, r)
		if f.Limit > 0 && len(out) == f.Limit {
			break
		}
	}
	return out, nil
}

// ErrNotFound is returned by Get for an unknown id.
var ErrNotFound = errors.New("no such history entry")

// Get returns the record with id, or the newest one whose id starts with it.
func (s *Store) Get(id string) (Record, error) {
	all, err := s.read()
	if err != nil {
		return Record{}, err
	}
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].ID == id || (id != "" && strings.HasPrefix(all[i].ID, id)) {
			return all[i], nil
		}
	}
	return Record{}, fmt.Errorf("%w: %s", ErrNotFound, id)
}

// Clear removes the history file.
func (s *Store) Clear() error {
	err := os.Remove(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (s *Store) read() ([]Record, error) {
	f, err := os.Open(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Record
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 64<<20)
	for sc.Scan() {
		var r Record
		if json.Unmarshal(sc.Bytes(), &r) == nil && r.ID != "" {
			out = append(out, r)
		}
	}
	return out, sc.Err()
}
