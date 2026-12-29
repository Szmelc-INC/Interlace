package pipeline

import (
	"errors"
	"strings"

	"github.com/spf13/pflag"
)

// The flags of both jobs live here, so that every front end has the same.

// Flags adds the options of the job.
func (j *DocsJob) Flags(f *pflag.FlagSet) {
	f.StringVar(&j.Name, "name", "", "name of the subject in titles and file names (default: that of TOPIC)")
	f.StringVar(&j.Section, "section", "", "manual section of the man page, such as 5 or 8 (default: that of the page read as a source, else 1); it does not choose what is read, a topic such as 'passwd(5)' does")
	f.StringSliceVarP(&j.Formats, "format", "f", nil, "formats to write: "+strings.Join(FormatIDs(), ", ")+" (default all)")
	f.StringSliceVarP(&j.Langs, "lang", "l", nil, "also translate every page into these languages: codes, or all for the common ones")
	f.StringArrayVar(&j.Sources, "source", nil, "also read this file (repeatable)")
	f.BoolVar(&j.Research, "research", false, "also research the topic on the web first (WrAPI chain research)")
	f.StringVarP(&j.Out, "output", "o", "", "copy finished pages into DIR")
	f.BoolVar(&j.Force, "force", false, "replace files in the output directory that differ")
	f.BoolVar(&j.Fresh, "fresh", false, "write everything again instead of going on (old pages are kept as .old)")
	f.BoolVar(&j.Save, "save", false, "also store finished pages in the local wiki (see: interlace pages)")
	f.BoolVarP(&j.Plan, "dry-run", "n", false, "show the sources and what is left to do without asking the AI")
}

// Flags adds the options of the job.
func (j *LocalesJob) Flags(f *pflag.FlagSet) {
	f.StringSliceVarP(&j.Langs, "to", "t", nil, "languages: codes such as pl,de,pt_BR, or all for the common ones")
	f.BoolVar(&j.Keys, "keys", false, "translate the keys, for JSON and YAML catalogs whose keys are the original texts")
	f.StringVarP(&j.Out, "output", "o", "", "directory of the translated files, or a path with {lang} in it; missing strings are added to existing files")
	f.IntVar(&j.Chunk, "chunk", 0, "strings per message to the AI (default 40)")
	f.BoolVarP(&j.Plan, "dry-run", "n", false, "count what is missing without asking the AI")
}

// Split cuts a command line into words. Quotes keep spaces together; a
// backslash is an ordinary character, as in Windows paths.
func Split(s string) ([]string, error) {
	var out []string
	var word strings.Builder
	var quote rune
	in := false
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(r)
		case r == '"' || r == '\'':
			quote, in = r, true
		case r == ' ' || r == '\t':
			if in {
				out = append(out, word.String())
				word.Reset()
			}
			in = false
		default:
			word.WriteRune(r)
			in = true
		}
	}
	if quote != 0 {
		return nil, errors.New("a quote is not closed")
	}
	if in {
		out = append(out, word.String())
	}
	return out, nil
}
