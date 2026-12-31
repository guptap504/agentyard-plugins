// Command agentyard-plugins validates the plugins in this repository as
// agentyard reads them, and optionally writes the published index and files.
//
//	go run .                      # validate all plugins in the current directory
//	go run . <plugins-dir>        # validate all plugins in a directory
//	go run . <plugins-dir> <out>  # validate and write index.json + files/<sha256>.lua
package main

import (
	"context"
	"fmt"
	"os"
)

func main() {
	switch len(os.Args) {
	case 1:
		validate(".")
	case 2:
		validate(os.Args[1])
	case 3:
		n, err := Publish(context.Background(), os.Args[1], os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("plugins:", n)
	default:
		fmt.Fprintln(os.Stderr, "usage: go run . [plugins-dir [output-dir]]")
		os.Exit(2)
	}
}

func validate(dir string) {
	n, err := Validate(context.Background(), dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("plugins:", n)
}
