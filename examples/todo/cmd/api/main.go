// Command api serves the Todo API.
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"example.com/todo-api/internal/config"
	"example.com/todo-api/internal/httpapi"
	"example.com/todo-api/internal/postgres"
)

const startTimeout = 30 * time.Second

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("the API stopped", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), startTimeout)
	defer cancel()
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close() // after Run has finished all requests

	api := httpapi.New(httpapi.Deps{
		Config: cfg,
		Log:    log,
		Todos:  postgres.NewTodos(db),
		Ready:  db.Ping,
	})
	return api.Run(cfg.Addr)
}
