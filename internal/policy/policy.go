// Package policy is the permission contract: what Interlace may do to a
// target. Levels are ordered; each includes everything below it.
package policy

import (
	"fmt"
	"strings"
)

// Level is a permission level.
type Level int

const (
	// Read inspects files and documentation; never runs or changes the target.
	Read Level = iota
	// Write may change files of the target (edits, generated docs).
	Write
	// Exec may run the target and its tools (e.g. `prog --help`, tests).
	Exec
	// Full has no restrictions.
	Full
)

var names = []string{"read", "write", "exec", "full"}

func (l Level) String() string {
	if l < Read || l > Full {
		return fmt.Sprintf("level(%d)", int(l))
	}
	return names[l]
}

// Names lists the levels in order.
func Names() []string { return append([]string(nil), names...) }

// Parse reads a level name.
func Parse(s string) (Level, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return Read, nil
	}
	for i, n := range names {
		if n == s {
			return Level(i), nil
		}
	}
	return Read, fmt.Errorf("unknown policy %q (want one of: %s)", s, strings.Join(names, ", "))
}

// DeniedError reports an action the policy does not allow.
type DeniedError struct {
	Action string
	Need   Level
	Have   Level
}

func (e *DeniedError) Error() string {
	return fmt.Sprintf("%s needs policy %q, current policy is %q (use --policy %s)", e.Action, e.Need, e.Have, e.Need)
}

// Check returns a *DeniedError when have is below need.
func Check(have, need Level, action string) error {
	if have >= need {
		return nil
	}
	return &DeniedError{Action: action, Need: need, Have: have}
}
