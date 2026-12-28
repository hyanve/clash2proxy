package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"clash2proxy/internal/api"
	"clash2proxy/internal/config"
	"clash2proxy/internal/crypto"
	"clash2proxy/internal/repo"
	"clash2proxy/internal/service"
	"clash2proxy/internal/store"
	"clash2proxy/web"
)

func main() {
	cfg := config.Load()

	masterKey, err := crypto.LoadOrCreateMasterKey(cfg.MasterKeyEnv, cfg.MasterKeyFile)
	if err != nil {
		log.Fatalf("load master key: %v", err)
	}
	fieldCipher, err := crypto.NewFieldCipher(masterKey)
	if err != nil {
		log.Fatalf("init field cipher: %v", err)
	}

	jwtKey, err := crypto.LoadOrCreateMasterKey(os.Getenv("CLASH2PROXY_JWT_SECRET"), cfg.JWTSecretFile)
	if err != nil {
		log.Fatalf("load jwt key: %v", err)
	}

	repository, err := repo.NewSQLiteRepo(cfg.DBPath, fieldCipher)
	if err != nil {
		log.Fatalf("init sqlite repo: %v", err)
	}

	memStore := store.NewMemoryStore(2000)
	app := service.NewApp(repository, memStore)
	app.Geo.LoadMMDB(cfg.DataDir)
	if err := app.Start(context.Background()); err != nil {
		log.Fatalf("start app: %v", err)
	}

	apiServer := api.NewServer(app, jwtKey, web.DistFS())
	httpSrv := &http.Server{
		Addr:              cfg.AdminAddr,
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	go func() {
		log.Printf("[admin] Web UI & API listening on %s", cfg.AdminAddr)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("admin http server: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Println("[main] shutting down gracefully...")
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutCtx)
	app.Stop()
}
