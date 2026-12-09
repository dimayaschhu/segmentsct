// Command segments runs the user segments service.
package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"

	"segmentsct/internal/app"
	"segmentsct/internal/config"
)

func main() {
	a, err := app.New(config.FromEnv())
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		a.Stop()
	}()

	log.Printf("segments service listening on %s", a.Addr())
	if err := a.Serve(); err != nil {
		log.Fatal(err)
	}
}
