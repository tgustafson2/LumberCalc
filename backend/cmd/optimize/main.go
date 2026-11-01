// Command optimize prints a buy list for one cut-list JSON file.
// The -file flag is the path. The command does not open a database.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"lumbercalc/backend/internal/cutlist"
)

func main() {
	file := flag.String("file", "", "cut list JSON file")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	body, err := os.ReadFile(*file)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	stdout, stderr, code := cutlist.Execute(ctx, body)
	os.Stderr.Write(stderr)
	os.Stdout.Write(stdout)
	os.Exit(code)
}
