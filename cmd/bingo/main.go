package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jrsap/bingo/internal/bingo"
	"github.com/jrsap/bingo/internal/server"
)

func defaultAddress() string {
	if port := os.Getenv("PORT"); port != "" {
		return "0.0.0.0:" + port
	}
	return "127.0.0.1:8080"
}

func main() {
	addr := flag.String("addr", defaultAddress(), "HTTP listen address")
	webDir := flag.String("web", "web", "directory containing web assets")
	dataPath := flag.String("data", "data/bingo.json", "path to the JSON data file when Upstash is not configured")
	flag.Parse()

	var store *bingo.Store
	var err error
	upstashURL := os.Getenv("UPSTASH_REDIS_REST_URL")
	upstashToken := os.Getenv("UPSTASH_REDIS_REST_TOKEN")
	if upstashURL != "" || upstashToken != "" {
		store, err = bingo.NewUpstashStore(upstashURL, upstashToken)
		if err == nil {
			log.Print("Using Upstash Redis persistence")
		}
	} else {
		store, err = bingo.NewStore(*dataPath)
	}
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
