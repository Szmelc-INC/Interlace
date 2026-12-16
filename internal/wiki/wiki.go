// Package wiki is the contract of the local knowledge base Interlace builds
// from everything it is pointed at.
//
// On-disk layout (frozen; FS implements it):
//
//	$XDG_DATA_HOME/interlace/wiki/          (default ~/.local/share/interlace/wiki)
//	├── index.json                          []Entry, rewritten atomically
//	└── <slug>/                             one directory per target
//	    ├── target.json                     the target.Target that was inspected
//	    ├── <recipe>.md                     one page per recipe (explain.md, usage.md, man.1.md, tldr.md, SKILL.md …)
//	    └── history/<recipe>-<unix>.md      previous versions
//
// A project can keep its own wiki in <project>/.interlace/wiki with the same
// layout. Slugs are lowercase names with a short hash of the target path for
// directories and files, so two "src" dirs never collide.
package wiki

import (
	"errors"
	"time"

	"github.com/Szmelc-INC/Interlace/internal/target"
)

// Entry indexes one stored page.
type Entry struct {
	Slug    string    `json:"slug"`
	Target  string    `json:"target"` // target name
	Kind    string    `json:"kind"`
	Path    string    `json:"path,omitempty"`
	Recipe  string    `json:"recipe"`
	File    string    `json:"file"` // relative to the wiki root
	Driver  string    `json:"driver,omitempty"`
	Updated time.Time `json:"updated"`

	// TargetInfo, when set, is written to <slug>/target.json by Put; it is
	// never part of the index.
	TargetInfo *target.Target `json:"-"`
}

// Store reads and writes wiki pages.
type Store interface {
	Put(e Entry, content string) (Entry, error)
	Get(slug, recipe string) (string, Entry, error)
	List() ([]Entry, error)
}

// ErrNotImplemented was returned before FS existed; kept for compatibility.
var ErrNotImplemented = errors.New("wiki store is not implemented yet")
