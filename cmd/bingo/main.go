package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/jrsap/bingo/internal/bingo"
	"github.com/jrsap/bingo/internal/server"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	webDir := flag.String("web", "web", "directory containing web assets")
	dataPath := flag.String("data", "data/bingo.json", "path to the JSON data file, or empty for in-memory storage")
	flag.Parse()

	store, err := bingo.NewStore(*dataPath)
	if err != nil {
		log.Fatal(err)
	}
	handler := server.New(store, *webDir)
	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Printf("Bingo listening on http://%s", *addr)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
