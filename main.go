package main

import (
	"log"
	"net/http"

	"github.com/BoonPlook/boonplook-backend/internal/controller"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", controller.Health)

	log.Println("API server listening on :8080")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		log.Fatal(err)
	}
}
