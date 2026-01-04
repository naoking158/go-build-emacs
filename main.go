package main

import (
	"context"
	"fmt"
	"naoking158/go-build-emacs/builder"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	// TODO: Make these configurable via flags
	cfg, err := builder.NewConfig("~/.cache/build-emacs", builder.V31, 10)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create builder config: %v\n", err)
		os.Exit(1)
	}

	builder := builder.NewBuilder(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	err = builder.Run(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "build failed: %v\n", err)
		os.Exit(1)
	}
}
