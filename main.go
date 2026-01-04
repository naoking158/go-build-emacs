package main

import (
	"context"
	"naoking158/go-build-emacs/builder"
	"os/signal"
	"syscall"
)

func main() {
	// TODO: Make these configurable via flags
	cfg, err := builder.NewConfig("~/.cache/build-emacs", builder.V31, 10)
	if err != nil {
		panic(err)
	}

	builder := builder.NewBuilder(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	_ = builder.Run(ctx)
}
