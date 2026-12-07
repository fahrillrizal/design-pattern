package main

import (
	"context"
	_ "embed"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	httpSwagger "github.com/swaggo/http-swagger"

	_ "warehouse-wms/docs"
	"warehouse-wms/httpapi"
	"warehouse-wms/warehouse"
)

//go:embed migrations/001_init.sql
var schemaSQL string

// @title           Warehouse Management System API
// @version         1.0
// @description     Strategy (picking & shipping) dan Observer (low stock, expiry, metrics) untuk manajemen gudang.
// @BasePath        /api/v1
func main() {
	if err := loadEnv(".env"); err != nil {
		log.Fatalf("load .env: %v", err)
	}

	ctx := context.Background()
	pool, err := warehouse.ConnectPG(ctx)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()

	if _, err := pool.Exec(ctx, schemaSQL); err != nil {
		log.Fatalf("apply schema: %v", err)
	}

	wh, err := warehouse.NewWarehouse(pool, warehouse.FIFOStrategy{}, warehouse.RegularShipping{})
	if err != nil {
		log.Fatal(err)
	}

	lowStock := warehouse.NewLowStockNotifier(logMessage)
	expiry := warehouse.NewExpiryWatcher(7*24*time.Hour, logMessage)
	metrics := warehouse.NewMetricsObserver()
	wh.Attach(metrics)
	wh.Attach(lowStock)
	wh.Attach(expiry)

	mux := http.NewServeMux()
	httpapi.NewHandler(wh, metrics).Register(mux)
	mux.Handle("/swagger/", httpSwagger.WrapHandler)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	addr := ":" + port
	log.Printf("listening on %s, swagger at http://localhost%s/swagger/index.html", addr, addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func logMessage(msg string) { log.Print(msg) }

// loadEnv sets KEY=VALUE pairs from path without overriding variables already in the environment.
// A missing file is not an error.
func loadEnv(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}
	return nil
}
