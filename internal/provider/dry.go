package provider

import (
	"context"
	"strings"
)

func init() { Register("dry", func(Settings) (Provider, error) { return Dry{}, nil }) }

// Dry answers with the request it would have sent. It needs no network and
// backs --dry-run and offline tests.
type Dry struct{}

// Name implements Provider.
func (Dry) Name() string { return "dry" }

// Ask implements Provider.
func (Dry) Ask(_ context.Context, r Request) (Answer, error) {
	if err := validate(r); err != nil {
		return Answer{}, err
	}
	var b strings.Builder
	for _, part := range []struct{ head, text string }{
		{"Role", r.Role}, {"Context", r.Context}, {"Prompt", r.Prompt},
	} {
		if strings.TrimSpace(part.text) == "" {
			continue
		}
		b.WriteString("# " + part.head + "\n\n" + strings.TrimSpace(part.text) + "\n\n")
	}
	return Answer{Text: strings.TrimSpace(b.String()), Driver: "dry"}, nil
}

// Drivers implements Provider.
func (Dry) Drivers(context.Context) ([]Driver, error) {
	return []Driver{{ID: "dry", Label: "Print the request instead of sending it", Default: true}}, nil
}
