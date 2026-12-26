package bingo

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var (
	ErrNotFound      = errors.New("card not found")
	ErrInvalidInput  = errors.New("invalid input")
	ErrInvalidSquare = errors.New("invalid square")
	ErrFreeSquare    = errors.New("the free square cannot be changed")
)

type Square struct {
	Text    string `json:"text"`
	Checked bool   `json:"checked"`
	Free    bool   `json:"free,omitempty"`
}

type Card struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Size      int       `json:"size"`
	Squares   []Square  `json:"squares"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Version   uint64    `json:"version"`
}

type diskState struct {
	Cards []Card `json:"cards"`
}

type Store struct {
	mu        sync.RWMutex
	cards     map[string]Card
	path      string
	snapshots snapshotStore
}

func NewStore(path string) (*Store, error) {
	s := &Store{cards: make(map[string]Card), path: path}
	if path == "" {
		return s, nil
	}

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read store: %w", err)
	}
	if err := s.load(data); err != nil {
		return nil, fmt.Errorf("decode store: %w", err)
	}
	return s, nil
}

func NewUpstashStore(endpoint, token string) (*Store, error) {
	snapshots, err := newUpstashSnapshotStore(endpoint, token)
	if err != nil {
		return nil, err
	}
	s := &Store{cards: make(map[string]Card), snapshots: snapshots}
	data, err := snapshots.Load()
	if errors.Is(err, errSnapshotNotFound) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load Upstash store: %w", err)
	}
	if err := s.load(data); err != nil {
		return nil, fmt.Errorf("decode Upstash store: %w", err)
	}
	return s, nil
}

func (s *Store) load(data []byte) error {
	var state diskState
	if err := json.Unmarshal(data, &state); err != nil {
		return err
	}
	for _, card := range state.Cards {
		s.cards[card.ID] = cloneCard(card)
	}
	return nil
}

func (s *Store) Create(title string, size int, items []string) (Card, error) {
	title = strings.TrimSpace(title)
	cleanItems := make([]string, len(items))
	for i, item := range items {
		cleanItems[i] = strings.TrimSpace(item)
	}
	if err := validateNewCard(title, size, cleanItems); err != nil {
		return Card{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	id, err := s.uniqueIDLocked()
	if err != nil {
		return Card{}, err
	}
	now := time.Now().UTC()
	squares := make([]Square, 0, size*size)
	itemIndex := 0
	center := -1
	if size%2 == 1 {
		center = size * size / 2
	}
	for i := 0; i < size*size; i++ {
		if i == center {
			squares = append(squares, Square{Text: "Free space", Checked: true, Free: true})
			continue
		}
		squares = append(squares, Square{Text: cleanItems[itemIndex]})
		itemIndex++
	}

	card := Card{
		ID:        id,
		Title:     title,
		Size:      size,
		Squares:   squares,
		CreatedAt: now,
		UpdatedAt: now,
		Version:   1,
	}
	s.cards[id] = card
	if err := s.saveLocked(); err != nil {
		delete(s.cards, id)
		return Card{}, err
	}
	return cloneCard(card), nil
}

func (s *Store) Get(id string) (Card, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	card, ok := s.cards[id]
	if !ok {
		return Card{}, ErrNotFound
	}
	return cloneCard(card), nil
}

func (s *Store) SetChecked(id string, index int, checked bool) (Card, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	card, ok := s.cards[id]
	if !ok {
		return Card{}, ErrNotFound
	}
	if index < 0 || index >= len(card.Squares) {
		return Card{}, ErrInvalidSquare
	}
	if card.Squares[index].Free {
		return Card{}, ErrFreeSquare
	}
	if card.Squares[index].Checked == checked {
		return cloneCard(card), nil
	}

	previous := card
	updated := cloneCard(card)
	updated.Squares[index].Checked = checked
	updated.UpdatedAt = time.Now().UTC()
	updated.Version++
	s.cards[id] = updated
	if err := s.saveLocked(); err != nil {
		s.cards[id] = previous
		return Card{}, err
	}
	return cloneCard(updated), nil
}

func (s *Store) Reset(id string) (Card, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	card, ok := s.cards[id]
	if !ok {
		return Card{}, ErrNotFound
	}

	changed := false
	for _, square := range card.Squares {
		if !square.Free && square.Checked {
			changed = true
			break
		}
	}
	if !changed {
		return cloneCard(card), nil
	}

	previous := card
	updated := cloneCard(card)
	for i := range updated.Squares {
		if !updated.Squares[i].Free {
			updated.Squares[i].Checked = false
		}
	}
	updated.UpdatedAt = time.Now().UTC()
	updated.Version++
	s.cards[id] = updated
	if err := s.saveLocked(); err != nil {
		s.cards[id] = previous
		return Card{}, err
	}
	return cloneCard(updated), nil
}

func validateNewCard(title string, size int, items []string) error {
	if title == "" {
		return fmt.Errorf("%w: title is required", ErrInvalidInput)
	}
	if utf8.RuneCountInString(title) > 80 {
		return fmt.Errorf("%w: title must be 80 characters or fewer", ErrInvalidInput)
	}
	if size != 3 && size != 4 && size != 5 {
		return fmt.Errorf("%w: size must be 3, 4, or 5", ErrInvalidInput)
	}
	expectedItems := size * size
	if size%2 == 1 {
		expectedItems--
	}
	if len(items) != expectedItems {
		return fmt.Errorf("%w: a %d by %d card needs exactly %d squares", ErrInvalidInput, size, size, expectedItems)
	}
	for _, item := range items {
		if item == "" {
			return fmt.Errorf("%w: squares cannot be empty", ErrInvalidInput)
		}
		if utf8.RuneCountInString(item) > 120 {
			return fmt.Errorf("%w: each square must be 120 characters or fewer", ErrInvalidInput)
		}
	}
	return nil
}

func (s *Store) uniqueIDLocked() (string, error) {
	for {
		bytes := make([]byte, 16)
		if _, err := rand.Read(bytes); err != nil {
			return "", fmt.Errorf("generate card ID: %w", err)
		}
		id := base64.RawURLEncoding.EncodeToString(bytes)
		if _, exists := s.cards[id]; !exists {
			return id, nil
		}
	}
}

func (s *Store) marshalLocked() ([]byte, error) {
	cards := make([]Card, 0, len(s.cards))
	for _, card := range s.cards {
		cards = append(cards, cloneCard(card))
	}
	sort.Slice(cards, func(i, j int) bool { return cards[i].ID < cards[j].ID })
	data, err := json.MarshalIndent(diskState{Cards: cards}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode store: %w", err)
	}
	return append(data, '\n'), nil
}

func (s *Store) saveLocked() error {
	if s.path == "" && s.snapshots == nil {
		return nil
	}
	data, err := s.marshalLocked()
	if err != nil {
		return err
	}
	if s.snapshots != nil {
		if err := s.snapshots.Save(data); err != nil {
			return fmt.Errorf("save Upstash store: %w", err)
		}
		return nil
	}

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create store directory: %w", err)
	}
	file, err := os.CreateTemp(dir, ".bingo-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary store: %w", err)
	}
	temporaryPath := file.Name()
	defer os.Remove(temporaryPath)

	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return fmt.Errorf("write store: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync store: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close store: %w", err)
	}
	if err := os.Rename(temporaryPath, s.path); err != nil {
		return fmt.Errorf("replace store: %w", err)
	}
	return nil
}

func cloneCard(card Card) Card {
	card.Squares = append([]Square(nil), card.Squares...)
	return card
}
