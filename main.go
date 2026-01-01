package main

import "naoking158/go-build-emacs/builder"

func main() {
	cfg := builder.Config{}

	builder := builder.NewBuilder(cfg)
	_ = builder.Run()
}
