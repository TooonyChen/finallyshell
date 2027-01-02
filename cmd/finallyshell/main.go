// Command finallyshell lists the connections saved in the Finallyshell app
// and runs commands on their servers, through the running app. The app
// ships it as a helper (resources/<platform>/bin), as the app itself has
// no console on Windows.
package main

import (
	"os"

	"finallyshell/internal/cli"
)

func main() { os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }
