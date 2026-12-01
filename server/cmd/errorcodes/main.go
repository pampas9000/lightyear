// Command errorcodes prints the error-code tables of package errorcodes as
// TypeScript. task gen:types writes its output to
// web/app/lib/types/error-codes.ts; task check compares the two.
package main

import (
	"os"

	"transcoder/server/internal/api/errorcodes"
)

func main() {
	if _, err := os.Stdout.Write(errorcodes.TypeScript()); err != nil {
		os.Exit(1)
	}
}
