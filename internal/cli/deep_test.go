package cli

import (
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/Szmelc-INC/Interlace/internal/provider"
)

func TestLimitFlags(t *testing.T) {
	const un = provider.Unlimited
	for _, c := range []struct {
		args  []string
		steps int
		time  time.Duration
	}{
		{nil, 0, 0},
		{[]string{"--steps", "0"}, un, un},
		{[]string{"--steps", "0", "--max-time", "2h"}, un, 2 * time.Hour},
		{[]string{"--steps", "9"}, 9, 0},
		{[]string{"--max-time", "0"}, 0, un},
	} {
		var l limitFlags
		cmd := &cobra.Command{}
		l.add(cmd)
		if err := cmd.ParseFlags(c.args); err != nil {
			t.Fatal(err)
		}
		if s, d, err := l.get(); err != nil || s != c.steps || d != c.time {
			t.Errorf("%v: %d %v %v", c.args, s, d, err)
		}
	}
	var l limitFlags
	cmd := &cobra.Command{}
	l.add(cmd)
	_ = cmd.ParseFlags([]string{"--steps", "-1"})
	if _, _, err := l.get(); err == nil {
		t.Error("negative steps accepted")
	}
}
