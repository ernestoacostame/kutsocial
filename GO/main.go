package main

import (
	"flag"
	"log"
	"net/http"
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
	app.StartWorker()
	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           app,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       600 * time.Second,
		WriteTimeout:      0, // Necesario para conexiones SSE de larga duración
		IdleTimeout:       120 * time.Second,
	}

	log.Printf("KutSocial (Go) escuchando en http://%s (driver=%s)", cfg.ListenAddr, cfg.DBDriver)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
