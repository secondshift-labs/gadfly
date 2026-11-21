// Command gadfly is the command-line program of the gadfly review skills.
package main

import (
	"os"

	"github.com/secondshift-labs/gadfly/internal/cli"
)

func main() {
	os.Exit(cli.Execute(cli.Process(), os.Args[1:]))
}
