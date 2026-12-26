package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jrsap/bingo/internal/bingo"
)

func newTestAPI(t *testing.T) *httptest.Server {
	t.Helper()
	store, err := bingo.NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	webDir, err := filepath.Abs(filepath.Join("..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	testServer := httptest.NewServer(New(store, webDir))
	t.Cleanup(testServer.Close)
	return testServer
}

func jsonRequest(t *testing.T, client *http.Client, method, url string, input any) (int, []byte, http.Header) {
	t.Helper()
	var body io.Reader
	if input != nil {
		switch value := input.(type) {
		case string:
			body = strings.NewReader(value)
		default:
			encoded, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			body = strings.NewReader(string(encoded))
		}
	}
	request, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	if input != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, data, response.Header.Clone()
}

func createTestCard(t *testing.T, testServer *httptest.Server, size int) bingo.Card {
	t.Helper()
	count := size*size - size%2
	items := make([]string, count)
	for i := range items {
		items[i] = fmt.Sprintf("Square %d", i+1)
	}
	status, body, headers := jsonRequest(t, testServer.Client(), http.MethodPost, testServer.URL+"/api/cards", map[string]any{
		"title": "Test game",
		"size":  size,
		"items": items,
	})
	if status != http.StatusCreated {
		t.Fatalf("create returned %d: %s", status, body)
	}
	var card bingo.Card
	if err := json.Unmarshal(body, &card); err != nil {
		t.Fatal(err)
	}
	if headers.Get("Location") != "/api/cards/"+card.ID {
		t.Fatalf("unexpected Location header: %q", headers.Get("Location"))
	}
	return card
}

func decodeCard(t *testing.T, body []byte) bingo.Card {
	t.Helper()
	var card bingo.Card
	if err := json.Unmarshal(body, &card); err != nil {
		t.Fatal(err)
	}
	return card
}

func TestCardAPI(t *testing.T) {
	testServer := newTestAPI(t)
	client := testServer.Client()

	status, body, _ := jsonRequest(t, client, http.MethodGet, testServer.URL+"/api/health", nil)
	if status != http.StatusOK || !strings.Contains(string(body), `"status":"ok"`) {
		t.Fatalf("unexpected health response: %d %s", status, body)
	}

	status, body, _ = jsonRequest(t, client, http.MethodPost, testServer.URL+"/api/cards", "{")
	if status != http.StatusBadRequest {
		t.Fatalf("invalid JSON returned %d: %s", status, body)
	}
	status, body, _ = jsonRequest(t, client, http.MethodPost, testServer.URL+"/api/cards", map[string]any{
		"title": "Invalid",
		"size":  3,
		"items": []string{"only one"},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid card returned %d: %s", status, body)
	}

	card := createTestCard(t, testServer, 3)
	if len(card.Squares) != 9 || !card.Squares[4].Free || !card.Squares[4].Checked {
		t.Fatalf("unexpected created card: %+v", card)
	}

	status, body, _ = jsonRequest(t, client, http.MethodGet, testServer.URL+"/api/cards/"+card.ID, nil)
	if status != http.StatusOK || decodeCard(t, body).ID != card.ID {
		t.Fatalf("get returned %d: %s", status, body)
	}
	status, _, _ = jsonRequest(t, client, http.MethodGet, testServer.URL+"/api/cards/missing", nil)
	if status != http.StatusNotFound {
		t.Fatalf("missing card returned %d", status)
	}

	status, body, _ = jsonRequest(t, client, http.MethodPut, testServer.URL+"/api/cards/"+card.ID+"/squares/0", map[string]bool{"checked": true})
	updated := decodeCard(t, body)
	if status != http.StatusOK || !updated.Squares[0].Checked || updated.Version != 2 {
		t.Fatalf("toggle returned %d: %s", status, body)
	}
	status, _, _ = jsonRequest(t, client, http.MethodPut, testServer.URL+"/api/cards/"+card.ID+"/squares/0", map[string]any{})
	if status != http.StatusBadRequest {
		t.Fatalf("missing checked value returned %d", status)
	}
	status, _, _ = jsonRequest(t, client, http.MethodPut, testServer.URL+"/api/cards/"+card.ID+"/squares/nope", map[string]bool{"checked": true})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid index returned %d", status)
	}
	status, _, _ = jsonRequest(t, client, http.MethodPut, testServer.URL+"/api/cards/"+card.ID+"/squares/4", map[string]bool{"checked": false})
	if status != http.StatusBadRequest {
		t.Fatalf("free square update returned %d", status)
	}

	status, body, _ = jsonRequest(t, client, http.MethodPost, testServer.URL+"/api/cards/"+card.ID+"/reset", nil)
	reset := decodeCard(t, body)
	if status != http.StatusOK || reset.Squares[0].Checked || !reset.Squares[4].Checked || reset.Version != 3 {
		t.Fatalf("reset returned %d: %s", status, body)
	}
}

func TestStaticFiles(t *testing.T) {
	testServer := newTestAPI(t)
	client := testServer.Client()

	tests := []struct {
		path        string
		contains    string
		contentType string
	}{
		{path: "/", contains: "Bingo Together", contentType: "text/html"},
		{path: "/static/app.js", contains: "EventSource", contentType: "text/javascript"},
		{path: "/static/styles.css", contains: ".bingo-grid", contentType: "text/css"},
		{path: "/manifest.webmanifest", contains: "Bingo Together", contentType: "application/manifest+json"},
		{path: "/sw.js", contains: "cacheName", contentType: "text/javascript"},
		{path: "/static/icons/icon.svg", contains: "<svg", contentType: "image/svg+xml"},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			status, body, headers := jsonRequest(t, client, http.MethodGet, testServer.URL+test.path, nil)
			if status != http.StatusOK {
				t.Fatalf("GET %s returned %d: %s", test.path, status, body)
			}
			if !strings.Contains(string(body), test.contains) {
				t.Fatalf("GET %s did not contain %q", test.path, test.contains)
			}
			if !strings.Contains(headers.Get("Content-Type"), test.contentType) {
				t.Fatalf("GET %s content type was %q", test.path, headers.Get("Content-Type"))
			}
		})
	}

	status, _, _ := jsonRequest(t, client, http.MethodGet, testServer.URL+"/static/missing.js", nil)
	if status != http.StatusNotFound {
		t.Fatalf("missing static file returned %d", status)
	}
}

func TestLiveEvents(t *testing.T) {
	testServer := newTestAPI(t)
	card := createTestCard(t, testServer, 3)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, testServer.URL+"/api/cards/"+card.ID+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := testServer.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("events returned %d", response.StatusCode)
	}
	if !strings.Contains(response.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("unexpected events content type: %q", response.Header.Get("Content-Type"))
	}

	reader := bufio.NewReader(response.Body)
	initial := readCardEvent(t, reader)
	if initial.ID != card.ID || initial.Version != 1 {
		t.Fatalf("unexpected initial event: %+v", initial)
	}

	status, body, _ := jsonRequest(t, testServer.Client(), http.MethodPut, testServer.URL+"/api/cards/"+card.ID+"/squares/0", map[string]bool{"checked": true})
	if status != http.StatusOK {
		t.Fatalf("toggle returned %d: %s", status, body)
	}
	updated := readCardEvent(t, reader)
	if updated.Version != 2 || !updated.Squares[0].Checked {
		t.Fatalf("unexpected update event: %+v", updated)
	}

	status, _, _ = jsonRequest(t, testServer.Client(), http.MethodGet, testServer.URL+"/api/cards/missing/events", nil)
	if status != http.StatusNotFound {
		t.Fatalf("missing card events returned %d", status)
	}
}

func readCardEvent(t *testing.T, reader *bufio.Reader) bingo.Card {
	t.Helper()
	eventType := ""
	var data strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		line = strings.TrimSpace(line)
		if line == "" {
			if data.Len() > 0 {
				break
			}
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventType = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		}
		if strings.HasPrefix(line, "data:") {
			data.WriteString(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if eventType != "card" {
		t.Fatalf("unexpected event type %q", eventType)
	}
	var card bingo.Card
	if err := json.Unmarshal([]byte(data.String()), &card); err != nil {
		t.Fatal(err)
	}
	return card
}
