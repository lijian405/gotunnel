package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/gotunnel/gotunnel/internal/config"
	"github.com/gotunnel/gotunnel/internal/server"
)

var version = "dev"

func main() {
	cfgPath := flag.String("config", "configs/server.toml", "path to server.toml")
	flag.Parse()

	cfg, err := config.LoadServerConfig(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		os.Exit(1)
	}

	log := newLogger(cfg.Log.Level, cfg.Log.File)
	srv, err := server.New(cfg, log, version)
	if err != nil {
		fmt.Fprintln(os.Stderr, "server:", err)
		os.Exit(1)
	}

	go func() {
		if err := srv.Run(); err != nil {
			log.Error("run", "err", err)
		}
	}()

	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	<-ch
	log.Info("shutting down")
	srv.Shutdown()
	log.Info("bye")
}

func newLogger(level, file string) *slog.Logger {
	var lvl slog.Level
	switch level {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: lvl}
	if file != "" {
		f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
		if err != nil {
			return slog.New(slog.NewJSONHandler(os.Stdout, opts))
		}
		return slog.New(slog.NewJSONHandler(f, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, opts))
}
