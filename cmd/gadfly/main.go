// Command gadfly is the command-line program of the gadfly review skills.
package main

import (
	"os"
	// The sweep reads the time at which a session limit resets, in the zone that the agent's screen names.
	// With the zone data in the binary, that time is the same instant on a machine that has no zone files.
	_ "time/tzdata"

	"github.com/secondshift-labs/gadfly/internal/cli"
)

func main() {
	os.Exit(cli.Execute(cli.Process(), os.Args[1:]))
}
