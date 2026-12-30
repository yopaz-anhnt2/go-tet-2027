package main

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	_ "github.com/lib/pq"
)

//go:embed assets/*.webp web/*.html web/*.css
var appFiles embed.FS

type appConfig struct {
	port        string
	databaseURL string
	s3Endpoint  string
	s3Region    string
	s3Bucket    string
}

func loadConfig() (appConfig, error) {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return appConfig{}, fmt.Errorf("PORT must be between 1 and 65535")
	}
	config := appConfig{
		port:        port,
		databaseURL: os.Getenv("DATABASE_URL"),
		s3Endpoint:  os.Getenv("AWS_ENDPOINT_URL_S3"),
		s3Region:    os.Getenv("AWS_REGION"),
		s3Bucket:    os.Getenv("S3_BUCKET"),
	}
	if config.databaseURL == "" {
		return appConfig{}, fmt.Errorf("DATABASE_URL is required")
	}
	if config.s3Endpoint == "" || config.s3Region == "" || config.s3Bucket == "" ||
		os.Getenv("AWS_ACCESS_KEY_ID") == "" || os.Getenv("AWS_SECRET_ACCESS_KEY") == "" {
		return appConfig{}, fmt.Errorf("S3 runtime variables are required")
	}
	return config, nil
}

func main() {
	if err := run(); err != nil {
		slog.Error("application stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	config, err := loadConfig()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	db, err := sql.Open("postgres", config.databaseURL)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	if err := migrateAndSeed(ctx, db); err != nil {
		return fmt.Errorf("prepare catalog: %w", err)
	}

	storage, err := newStorageClient(ctx, config)
	if err != nil {
		return fmt.Errorf("configure file storage: %w", err)
	}
	if err := seedImages(ctx, storage); err != nil {
		return fmt.Errorf("store product images: %w", err)
	}

	app, err := newApp(db, storage)
	if err != nil {
		return fmt.Errorf("prepare templates: %w", err)
	}
	server := &http.Server{
		Addr:              "0.0.0.0:" + config.port,
		Handler:           app.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      25 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	slog.Info("shop ready", "port", config.port, "products", len(seedProducts))
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("listen: %w", err)
	}
	return nil
}
