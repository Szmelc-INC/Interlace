// Command interlace is the universal agentic interface layer.
package main

import (
	"os"
	"runtime/debug"
	"strings"

	"github.com/Szmelc-INC/Interlace/internal/cli"
)

// version is set by the packages: -ldflags "-X main.version=…" (PKGBUILD,
// flake.nix). Builds without it (go install …@v0.1.0, the release binaries
// for Szmelc Core) fall back to the module version Go stamps from the tag.
var version = ""

func main() { os.Exit(cli.Execute(buildVersion())) }

func buildVersion() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		// A release build checks out the tag and may leave files behind,
		// hence the +dirty suffix.
		v := strings.TrimSuffix(strings.TrimPrefix(bi.Main.Version, "v"), "+dirty")
		if v != "" && v != "(devel)" {
			return v
		}
	}
	return "dev"
}
