package main

import (
	"fmt"
	laravel "go.laravel.com"
	"os"

	"app/bootstrap"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		if err := probe(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	laravel.Run(bootstrap.Options())
}
