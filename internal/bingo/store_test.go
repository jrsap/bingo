package bingo

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func makeItems(count int) []string {
	items := make([]string, count)
	for i := range items {
		items[i] = fmt.Sprintf("Square %d", i+1)
	}
	return items
}

func TestStoreCreateGetAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "bingo.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}

	card, err := store.Create("  Movie night  ", 5, makeItems(24))
	if err != nil {
		t.Fatal(err)
	}
	if card.ID == "" {
		t.Fatal("expected a card ID")
	}
	if card.Title != "Movie night" {
		t.Fatalf("title was not trimmed: %q", card.Title)
	}
	if card.Size != 5 || len(card.Squares) != 25 {
		t.Fatalf("unexpected card dimensions: size=%d squares=%d", card.Size, len(card.Squares))
	}
	if card.Version != 1 {
		t.Fatalf("expected version 1, got %d", card.Version)
	}
	free := card.Squares[12]
	if !free.Free || !free.Checked || free.Text != "Free space" {
		t.Fatalf("unexpected free square: %+v", free)
	}
	if card.Squares[0].Text != "Square 1" || card.Squares[24].Text != "Square 24" {
		t.Fatal("items were not placed around the free square")
	}

	fetched, err := store.Get(card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(card.Squares, fetched.Squares) {
		t.Fatal("get returned different squares")
	}

	reloaded, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	persisted, err := reloaded.Get(card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Title != card.Title || persisted.Version != card.Version || !reflect.DeepEqual(persisted.Squares, card.Squares) {
		t.Fatal("persisted card does not match the created card")
	}
	if !persisted.CreatedAt.Equal(card.CreatedAt) || !persisted.UpdatedAt.Equal(card.UpdatedAt) {
		t.Fatal("persisted timestamps do not match")
	}
}

func TestStoreEvenCardHasNoFreeSquare(t *testing.T) {
	store, err := NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	card, err := store.Create("Four by four", 4, makeItems(16))
	if err != nil {
		t.Fatal(err)
	}
	if len(card.Squares) != 16 {
		t.Fatalf("expected 16 squares, got %d", len(card.Squares))
	}
	for _, square := range card.Squares {
		if square.Free || square.Checked {
			t.Fatalf("even card contains a free or checked square: %+v", square)
		}
	}
}

func TestStoreValidation(t *testing.T) {
	tests := []struct {
		name  string
		title string
		size  int
		items []string
	}{
		{name: "missing title", size: 3, items: makeItems(8)},
		{name: "long title", title: strings.Repeat("x", 81), size: 3, items: makeItems(8)},
		{name: "invalid size", title: "Card", size: 6, items: makeItems(35)},
		{name: "wrong item count", title: "Card", size: 3, items: makeItems(7)},
		{name: "empty item", title: "Card", size: 3, items: append(makeItems(7), "  ")},
		{name: "long item", title: "Card", size: 3, items: append(makeItems(7), strings.Repeat("x", 121))},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store, err := NewStore("")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.Create(test.title, test.size, test.items); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}

func TestStoreSetCheckedAndReset(t *testing.T) {
	store, err := NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	card, err := store.Create("Game", 3, makeItems(8))
	if err != nil {
		t.Fatal(err)
	}

	updated, err := store.SetChecked(card.ID, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.Squares[0].Checked || updated.Version != 2 {
		t.Fatalf("square was not checked: %+v", updated)
	}

	unchanged, err := store.SetChecked(card.ID, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.Version != updated.Version {
		t.Fatal("a no-op update incremented the version")
	}

	unchanged.Squares[0].Text = "Changed outside the store"
	fetched, err := store.Get(card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fetched.Squares[0].Text != "Square 1" {
		t.Fatal("store returned shared mutable state")
	}

	if _, err := store.SetChecked(card.ID, 4, false); !errors.Is(err, ErrFreeSquare) {
		t.Fatalf("expected ErrFreeSquare, got %v", err)
	}
	if _, err := store.SetChecked(card.ID, 9, true); !errors.Is(err, ErrInvalidSquare) {
		t.Fatalf("expected ErrInvalidSquare, got %v", err)
	}
	if _, err := store.SetChecked("missing", 0, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	reset, err := store.Reset(card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reset.Version != 3 || reset.Squares[0].Checked || !reset.Squares[4].Checked {
		t.Fatalf("unexpected reset card: %+v", reset)
	}
	resetAgain, err := store.Reset(card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if resetAgain.Version != reset.Version {
		t.Fatal("a no-op reset incremented the version")
	}
}

func TestStoreRollsBackFailedSave(t *testing.T) {
	store, err := NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	card, err := store.Create("Game", 3, makeItems(8))
	if err != nil {
		t.Fatal(err)
	}
	store.path = t.TempDir()

	if _, err := store.SetChecked(card.ID, 0, true); err == nil {
		t.Fatal("expected the save to fail")
	}
	fetched, err := store.Get(card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fetched.Version != card.Version || fetched.Squares[0].Checked {
		t.Fatal("failed save was not rolled back")
	}
}

func TestStoreConcurrentUpdates(t *testing.T) {
	store, err := NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	card, err := store.Create("Game", 3, makeItems(8))
	if err != nil {
		t.Fatal(err)
	}

	indexes := []int{0, 1, 2, 3, 5, 6, 7, 8}
	errorsChannel := make(chan error, len(indexes))
	var waitGroup sync.WaitGroup
	for _, index := range indexes {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			_, err := store.SetChecked(card.ID, index, true)
			errorsChannel <- err
		}()
	}
	waitGroup.Wait()
	close(errorsChannel)
	for err := range errorsChannel {
		if err != nil {
			t.Fatal(err)
		}
	}

	updated, err := store.Get(card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != 9 {
		t.Fatalf("expected version 9, got %d", updated.Version)
	}
	for _, index := range indexes {
		if !updated.Squares[index].Checked {
			t.Fatalf("square %d was not checked", index)
		}
	}
}
