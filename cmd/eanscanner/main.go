package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	coreapp "eanscanner/internal/app"
	"eanscanner/internal/gui"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	application, err := coreapp.New(coreapp.Options{})
	if err != nil {
		slog.Error("startup failed", "error", err)
		os.Exit(1)
	}
	if err := application.Start(ctx); err != nil {
		slog.Error("serial startup failed", "error", err)
		_ = application.Close()
		os.Exit(1)
	}

	g := gui.New(application)
	go func() {
		<-ctx.Done()
		g.Quit()
	}()
	g.Run()
	_ = application.Close()
}
