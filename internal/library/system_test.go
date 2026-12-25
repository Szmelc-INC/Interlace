package library

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Szmelc-INC/Interlace/internal/i18n"
)

func TestParseApropos(t *testing.T) {
	items := parseApropos([]byte("tar (1)              - an archiving utility\nIO::Socket::IP (3perl) - sockets\nfoo, bar (8) - two names\ngarbage line\n"))
	if len(items) != 4 {
		t.Fatalf("items: %+v", items)
	}
	ids := map[string]bool{}
	for _, it := range items {
		ids[it.ID] = true
	}
	for _, id := range []string{"1/tar", "3perl/IO::Socket::IP", "8/foo", "8/bar"} {
		if !ids[id] {
			t.Errorf("missing %s in %v", id, ids)
		}
	}
}

func TestTldrSource(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(dir, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("pages/common/tar.md", "# tar\n\n> Archiving utility.\n\n- Create:\n\n`tar cf {{a.tar}} {{dir}}`\n")
	write("pages/common/rsync.md", "# rsync\n\n> Transfer files.\n")
	// Pages of the running system's platform are listed, not of others.
	plat := map[string]string{"darwin": "osx"}[runtime.GOOS]
	if plat == "" {
		plat = runtime.GOOS
	}
	write("pages/"+plat+"/apt.md", "# apt\n\n> Debian packages.\n")
	write("pages/sunos/zzz.md", "# zzz\n\n> Elsewhere.\n")
	write("pages.pl/common/tar.md", "# tar\n\n> Narzędzie do archiwizacji.\n")
	write("pages.pl/linux/.keep", "")
	t.Setenv("TLDR_CACHE_DIR", dir)
	if TldrDir() != filepath.Join(dir, "pages") {
		t.Fatalf("TldrDir = %q", TldrDir())
	}
	s := tldrSource{TldrDir()}
	ctx := context.Background()
	items, err := s.List(ctx)
	if err != nil || len(items) != 3 || items[0].Title != "apt" || items[2].Subtitle != "Archiving utility." {
		t.Fatalf("en list: %+v %v", items, err)
	}
	if err := i18n.Load("pl", ""); err != nil {
		t.Fatal(err)
	}
	defer i18n.Load("en", "")
	items, _ = s.List(ctx)
	var tar Item
	for _, it := range items {
		if it.Title == "tar" {
			tar = it
		}
	}
	if len(items) != 3 || tar.Subtitle != "Narzędzie do archiwizacji." {
		t.Fatalf("pl list with fallback: %+v", items)
	}
	d, err := s.Get(ctx, "common/rsync") // only in English
	if err != nil || !strings.Contains(d.Markdown, "Transfer files") {
		t.Fatalf("fallback get: %v %q", err, d.Markdown)
	}
}
