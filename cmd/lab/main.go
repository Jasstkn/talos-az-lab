package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/Jasstkn/talos-az-lab/internal/config"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] != "validate" {
		return fmt.Errorf("usage: lab validate -config <lab.json>")
	}
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	path := fs.String("config", "config/lab.example.json", "non-secret lab configuration")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments")
	}
	if _, err := config.Load(*path); err != nil {
		return err
	}
	fmt.Println("Configuration valid; external network inventory and Azure quota checks still require operator review.")
	return nil
}
