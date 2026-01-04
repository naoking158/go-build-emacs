package main

import (
	"context"
	"naoking158/go-build-emacs/builder"
	"os/signal"
	"syscall"
)

func main() {
	cfg := builder.NewConfig("./workdir", builder.V31)

	builder := builder.NewBuilder(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	_ = builder.Run(ctx)
}
