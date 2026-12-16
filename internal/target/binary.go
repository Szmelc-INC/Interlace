package target

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Szmelc-INC/Interlace/internal/policy"
)

func init() { Register(20, binaryDetector{}) }

// binaryDetector handles programs on PATH. Under the read policy it only
// reads the man page; running `prog --help` needs exec, because a program
// that ignores --help would simply run.
type binaryDetector struct{}

func (binaryDetector) Name() string { return "binary" }

func (binaryDetector) Detect(ctx context.Context, input string, o Options) (Target, bool, error) {
	if strings.ContainsAny(input, `/\`) {
		return Target{}, false, nil
	}
	path, err := exec.LookPath(input)
	if err != nil {
		return Target{}, false, nil
	}
	if abs, err := filepath.EvalSymlinks(path); err == nil {
		path = abs
	}
	t := Target{Name: input, Kind: KindBinary, Path: path}
	if text := run(ctx, "man", "-P", "cat", input); text != "" {
		d, cut := clip(text, o.MaxDocBytes*2)
		t.Docs = append(t.Docs, Doc{Source: "man " + input, Text: d, Truncated: cut})
	} else {
		t.Notes = append(t.Notes, "no man page")
	}
	if o.Policy >= policy.Exec {
		help := run(ctx, input, "--help")
		if help == "" {
			help = run(ctx, input, "-h")
		}
		if help != "" {
			d, cut := clip(help, o.MaxDocBytes)
			t.Docs = append(t.Docs, Doc{Source: input + " --help", Text: d, Truncated: cut})
		}
	} else {
		t.Notes = append(t.Notes, "--help not run (needs policy exec)")
	}
	return t, true, nil
}

// run executes a command briefly with no stdin and returns its output.
func run(ctx context.Context, name string, args ...string) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(cmd.Environ(), "MANWIDTH=100", "MAN_KEEP_FORMATTING=0", "NO_COLOR=1", "PAGER=cat")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	_ = cmd.Run()
	if ctx.Err() != nil {
		return ""
	}
	return stripOverstrike(strings.TrimSpace(out.String()))
}

// stripOverstrike removes the "x\bx" bold/underline encoding of man output.
func stripOverstrike(s string) string {
	if !strings.Contains(s, "\b") {
		return s
	}
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if i+1 < len(rs) && rs[i+1] == '\b' {
			i++ // skip the char and the backspace; the next char is kept
			continue
		}
		b.WriteRune(rs[i])
	}
	return b.String()
}
