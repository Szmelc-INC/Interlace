package history

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAppendListGet(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "sub", "history.jsonl"))
	if rs, err := s.List(Filter{}); err != nil || len(rs) != 0 {
		t.Fatalf("empty store: %v %v", rs, err)
	}
	base := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	for i, q := range []string{"first question", "second", "third"} {
		r := Record{Recipe: "ask", Input: ".", Target: "proj", Question: q, Answer: "answer " + q, Time: base.Add(time.Duration(i) * time.Minute)}
		if i == 1 {
			r.Recipe, r.Error = "tldr", "boom"
		}
		if _, err := s.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	// A broken line must not hide the rest.
	f, _ := os.OpenFile(s.Path, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("{not json\n")
	f.Close()

	rs, err := s.List(Filter{})
	if err != nil || len(rs) != 3 || rs[0].Question != "third" {
		t.Fatalf("list newest first: %+v %v", rs, err)
	}
	if rs, _ := s.List(Filter{Limit: 1}); len(rs) != 1 {
		t.Fatalf("limit: %d", len(rs))
	}
	if rs, _ := s.List(Filter{Failed: true}); len(rs) != 1 || rs[0].Recipe != "tldr" {
		t.Fatalf("failed: %+v", rs)
	}
	if rs, _ := s.List(Filter{Query: "FIRST"}); len(rs) != 1 {
		t.Fatalf("query: %+v", rs)
	}
	if rs, _ := s.List(Filter{Recipe: "ask"}); len(rs) != 2 {
		t.Fatalf("recipe: %+v", rs)
	}
	got, err := s.Get(rs[0].ID[:15])
	if err != nil || got.ID != rs[0].ID {
		t.Fatalf("get by prefix: %+v %v", got, err)
	}
	if _, err := s.Get("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if rs, _ := s.List(Filter{}); len(rs) != 0 {
		t.Fatal("not cleared")
	}
}
