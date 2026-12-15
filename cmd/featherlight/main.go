// Command featherlight lets you chat with Claude on old laptops using your
// own Anthropic API key. See https://github.com/jaysmith202087/featherlight.
package main

import (
	"os"

	"github.com/jaysmith202087/featherlight/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
