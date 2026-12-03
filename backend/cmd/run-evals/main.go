package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/evals"
	"screenshot-to-code/backend/internal/generation"
	"screenshot-to-code/backend/internal/preview"
	"screenshot-to-code/backend/internal/storage"
)

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("run-evals", flag.ContinueOnError)
	flags.SetOutput(stderr)
	stack := flags.String("stack", "", "generated code stack")
	model := flags.String("model", "", "model identifier as listed by GET /models")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if err := evals.Validate(*stack, *model); err != nil {
		return err
	}
	cfg, err := config.Load(".")
	if err != nil {
		return err
	}
	db, err := storage.Open(cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	browser := &preview.Chromium{}
	defer browser.Close()
	suite := evals.Suite{Generation: generation.Service{DB: db, Browser: browser}}
	batch, err := suite.Prepare(evals.Request{Stack: *stack, Models: []string{*model}})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Running evals for %s model\n", *model)
	files, err := suite.Run(ctx, batch, func(event evals.Object) {
		if event["type"] == "task_complete" {
			if event["success"] == true {
				fmt.Fprintf(stdout, "Successfully processed and wrote %s\n", event["output_file"])
			} else {
				fmt.Fprintf(stderr, "%s: %v\n", event["input_file"], event["error"])
			}
		}
	})
	if err == nil {
		fmt.Fprintf(stdout, "%d output files in %s\n", len(files), batch.Groups[0].OutputDir)
	}
	return err
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
