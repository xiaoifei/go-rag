package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"xiaoifei.top/go-rag/app"
	"xiaoifei.top/go-rag/config"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := app.Run(ctx, config.Load())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
