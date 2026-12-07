// Command deplens is the entrypoint; all logic lives in internal/.
package main

import (
	"os"

	"github.com/fabenejr/deplens/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
