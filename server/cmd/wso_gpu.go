package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/WilliamsStudentsOnline/wso-gpu/config"
	"github.com/WilliamsStudentsOnline/wso-gpu/lib/llm"
	"github.com/WilliamsStudentsOnline/wso-gpu/server"
)

func main() {
	var configPath string
	var development bool
	flag.StringVar(&configPath, "config", "", "path to config file")
	flag.BoolVar(&development, "development", false, "use development config")
	flag.Parse()
	if development && configPath == "" {
		configPath = filepath.Join("config", "environment", "development.yaml")
	}

	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		panic("config: " + err.Error())
	}
	log, err := config.NewLogger(cfg)
	if err != nil {
		panic("logger: " + err.Error())
	}
	defer log.Sync()

	r, err := server.SetupRouter(cfg, llm.New(cfg.OllamaURL), log)
	if err != nil {
		log.Fatalw("router", "error", err)
	}

	srv := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      cfg.RequestTimeout + 30*time.Second,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12},
	}
	go func() {
		log.Infow("listening", "addr", srv.Addr, "env", cfg.Env, "tls", cfg.TLS())
		var err error
		if cfg.TLS() {
			err = srv.ListenAndServeTLS(cfg.TLSCertFile, cfg.TLSKeyFile)
		} else {
			err = srv.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalw("listen", "error", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Errorw("shutdown", "error", err)
	}
}
