package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/ClickHouse/clickhouse-go/v2"
	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"

	"github.com/adortb/adortb-experiment/internal/allocator"
	"github.com/adortb/adortb-experiment/internal/api"
	"github.com/adortb/adortb-experiment/internal/cache"
	"github.com/adortb/adortb-experiment/internal/metrics"
	"github.com/adortb/adortb-experiment/internal/repo"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	pgDSN := envOr("PG_DSN", "postgres://adortb:adortb_dev@localhost:5432/adortb?sslmode=disable")
	redisDSN := envOr("REDIS_ADDR", "localhost:6379")
	chDSN := envOr("CH_DSN", "clickhouse://localhost:9000/default")
	port := envOr("PORT", "8088")

	// PostgreSQL
	pgDB, err := sql.Open("postgres", pgDSN)
	if err != nil {
		slog.Error("open pg", "err", err)
		os.Exit(1)
	}
	defer pgDB.Close()
	pgDB.SetMaxOpenConns(30)
	pgDB.SetMaxIdleConns(10)
	pgDB.SetConnMaxLifetime(5 * time.Minute)

	if err := pingWithRetry(pgDB, 5); err != nil {
		slog.Error("ping pg", "err", err)
		os.Exit(1)
	}

	// Redis
	rdb := redis.NewClient(&redis.Options{Addr: redisDSN})
	defer rdb.Close()
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		slog.Warn("redis ping failed, cache disabled", "err", err)
	}

	// ClickHouse
	chDB, err := sql.Open("clickhouse", chDSN)
	if err != nil {
		slog.Error("open clickhouse", "err", err)
		os.Exit(1)
	}
	defer chDB.Close()

	// 依赖注入
	expRepo := repo.NewExperimentRepo(pgDB)
	layRepo := repo.NewLayerRepo(pgDB)
	alloc := allocator.New()
	redisCache := cache.NewRedisCache(rdb)
	chRepo := metrics.NewClickHouseRepo(chDB)

	h := api.NewHandler(expRepo, layRepo, alloc, redisCache, chRepo)
	mux := http.NewServeMux()
	h.Register(mux)

	srv := &http.Server{
		Addr:         fmt.Sprintf(":%s", port),
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		slog.Info("experiment service starting", "port", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	slog.Info("shutting down")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func pingWithRetry(db *sql.DB, attempts int) error {
	for i := range attempts {
		if err := db.Ping(); err == nil {
			return nil
		} else if i == attempts-1 {
			return err
		}
		time.Sleep(time.Duration(i+1) * time.Second)
	}
	return nil
}
