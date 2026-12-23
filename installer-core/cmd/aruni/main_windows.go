package main

import (
	"fmt"
	"os"

	"connect-installer.local/core/adapters/aruni"
	"connect-installer.local/core/core"
)

func main() {
	a := aruni.New()
	if handled, err := a.RunUpdate(os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := core.Run(a.Config(), a); err != nil {
		panic(err)
	}
}
