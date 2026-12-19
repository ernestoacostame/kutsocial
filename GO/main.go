package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	cfgPath := flag.String("config", "config.json", "Ruta al config.json de KutSocial")
	flag.Parse()

	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		log.Printf("Aviso leyendo %s (%v), usando valores por defecto", *cfgPath, err)
	}

	store, err := OpenStore(cfg)
	if err != nil {
		log.Fatalf("No se pudo abrir BD (%s): %v", cfg.DBDriver, err)
	}
	defer store.Close()

	app := NewApp(cfg, store)
	workerCtx, cancelWorker := context.WithCancel(context.Background())
	defer cancelWorker()
	app.StartWorkerWithContext(workerCtx)

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           app,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       600 * time.Second,
		WriteTimeout:      0, // Necesario para conexiones SSE de larga duración
		IdleTimeout:       120 * time.Second,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	go func() {
		log.Printf("KutSocial (Go) escuchando en http://%s (driver=%s)", cfg.ListenAddr, cfg.DBDriver)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	<-stop
	log.Printf("Apagando KutSocial (Go) de forma segura...")
	cancelWorker()
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutCancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		log.Printf("Error durante shutdown: %v", err)
	}
}
