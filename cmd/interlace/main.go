// Command interlace is the universal agentic interface layer.
package main

import (
	"os"

	"github.com/Szmelc-INC/Interlace/internal/cli"
)

var version = "0.1.0-dev"

func main() { os.Exit(cli.Execute(version)) }
