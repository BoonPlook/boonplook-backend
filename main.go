package main

import (
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/BoonPlook/boonplook-backend/internal/controller"
	"github.com/BoonPlook/boonplook-backend/internal/repository"
	"github.com/BoonPlook/boonplook-backend/internal/service"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	db, err := repository.OpenPostgres()
	if err != nil {
		return fmt.Errorf("database connection failed: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("get database connection: %w", err)
	}
	defer sqlDB.Close()

	auth, err := service.NewAuthService(db, os.Getenv("LINE_CHANNEL_ID"), os.Getenv("JWT_SECRET"))
	if err != nil {
		return fmt.Errorf("configure authentication: %w", err)
	}

	mux := http.NewServeMux()
	controller.NewAuthHandler(auth).RegisterRoutes(mux)

	log.Println("API server listening on :8080")
	return http.ListenAndServe(":8080", mux)
}
