package library

import (
	"context"
	"strings"
	"testing"

	"github.com/Szmelc-INC/Interlace/internal/config"
	"github.com/Szmelc-INC/Interlace/internal/engine"
)

func TestSources(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	c := config.Default()
	c.Provider = "dry"
	dir := t.TempDir()
	e, err := engine.New(c, dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := e.Run(ctx, engine.Job{Recipe: "ask", Input: dir, Question: "what is here?", Save: true}); err != nil {
		t.Fatal(err)
	}
	got := map[string]Source{}
	for _, s := range Sources(e) {
		got[s.ID()] = s
	}
	for _, id := range []string{"history", "wiki", "skills", "recipes"} {
		s, ok := got[id]
		if !ok {
			t.Fatalf("source %s missing", id)
		}
		items, err := s.List(ctx)
		if err != nil || len(items) == 0 {
			t.Fatalf("%s: %d items, %v", id, len(items), err)
		}
		d, err := s.Get(ctx, items[0].ID)
		if err != nil || strings.TrimSpace(d.Markdown) == "" {
			t.Fatalf("%s get %s: %v", id, items[0].ID, err)
		}
	}
	hs, _ := got["history"].List(ctx)
	if hs[0].Question != "what is here?" || hs[0].Recipe != "ask" {
		t.Fatalf("history item: %+v", hs[0])
	}
	rs, _ := got["recipes"].List(ctx)
	if f := Filter(rs, "TLDR write"); len(f) != 1 || f[0].ID != "tldr" {
		t.Fatalf("filter: %+v", f)
	}
	ranked := Filter([]Item{{Title: "star", Subtitle: "x"}, {Title: "x", Subtitle: "about tar"}, {Title: "tarball"}, {Title: "tar"}}, "tar")
	if len(ranked) != 4 || ranked[0].Title != "tar" || ranked[1].Title != "tarball" || ranked[2].Title != "star" {
		t.Fatalf("ranking: %+v", ranked)
	}
}
