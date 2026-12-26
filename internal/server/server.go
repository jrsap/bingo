package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/jrsap/bingo/internal/bingo"
)

type Server struct {
	store  *bingo.Store
	broker *bingo.Broker
	webDir string
	mux    *http.ServeMux
}

func New(store *bingo.Store, webDir string) *Server {
	s := &Server{
		store:  store,
		broker: bingo.NewBroker(),
		webDir: webDir,
		mux:    http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("POST /api/cards", s.handleCreate)
	s.mux.HandleFunc("GET /api/cards/{id}", s.handleGet)
	s.mux.HandleFunc("GET /api/cards/{id}/events", s.handleEvents)
	s.mux.HandleFunc("PUT /api/cards/{id}/squares/{index}", s.handleSetSquare)
	s.mux.HandleFunc("POST /api/cards/{id}/reset", s.handleReset)
	s.mux.HandleFunc("GET /{$}", s.serveWebFile("index.html"))
	s.mux.HandleFunc("GET /manifest.webmanifest", s.serveWebFile("manifest.webmanifest"))
	s.mux.HandleFunc("GET /sw.js", s.serveWebFile("sw.js"))
	s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.Dir(filepath.Join(s.webDir, "static")))))
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Title string   `json:"title"`
		Size  int      `json:"size"`
		Items []string `json:"items"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "Request body must be one valid JSON object.")
		return
	}

	card, err := s.store.Create(input.Title, input.Size, input.Items)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	w.Header().Set("Location", "/api/cards/"+card.ID)
	writeJSON(w, http.StatusCreated, card)
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	card, err := s.store.Get(r.PathValue("id"))
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, card)
}

func (s *Server) handleSetSquare(w http.ResponseWriter, r *http.Request) {
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Square index must be an integer.")
		return
	}
	var input struct {
		Checked *bool `json:"checked"`
	}
	if err := decodeJSON(w, r, &input); err != nil || input.Checked == nil {
		writeError(w, http.StatusBadRequest, "Request body must contain a boolean checked value.")
		return
	}

	card, err := s.store.SetChecked(r.PathValue("id"), index, *input.Checked)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, card)
	s.broker.Publish(card.ID)
}

func (s *Server) handleReset(w http.ResponseWriter, r *http.Request) {
	card, err := s.store.Reset(r.PathValue("id"))
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, card)
	s.broker.Publish(card.ID)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	cardID := r.PathValue("id")
	updates, cancel := s.broker.Subscribe(cardID)
	defer cancel()

	if _, err := s.store.Get(cardID); err != nil {
		s.writeStoreError(w, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "Live updates are not supported.")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	sendCard := func() bool {
		card, err := s.store.Get(cardID)
		if err != nil {
			return false
		}
		data, err := json.Marshal(card)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: card\ndata: %s\n\n", data); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !sendCard() {
		return
	}

	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case _, open := <-updates:
			if !open || !sendCard() {
				return
			}
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) serveWebFile(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if name == "manifest.webmanifest" {
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		http.ServeFile(w, r, filepath.Join(s.webDir, name))
	}
}

func (s *Server) writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, bingo.ErrNotFound):
		writeError(w, http.StatusNotFound, "Card not found.")
	case errors.Is(err, bingo.ErrInvalidInput), errors.Is(err, bingo.ErrInvalidSquare), errors.Is(err, bingo.ErrFreeSquare):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		log.Printf("store error: %v", err)
		writeError(w, http.StatusInternalServerError, "The card could not be saved.")
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, destination any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain only one JSON object")
	}
	return nil
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
