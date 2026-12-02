// Command guestbook is a small guestbook that shows the parts of an app
// Spectivis Cloud runs for you.
//
// Serve the app with no arguments. The release command runs migrations:
//
//	./out migrate
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		if err := migrate(); err != nil {
			fmt.Fprintln(os.Stderr, "migrate:", err)
			os.Exit(1)
		}
		fmt.Println("migrated")
		return
	}

	if err := serve(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
