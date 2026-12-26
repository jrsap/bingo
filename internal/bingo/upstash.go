package bingo

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const upstashSnapshotKey = "bingo:cards:v1"

var errSnapshotNotFound = errors.New("snapshot not found")

type snapshotStore interface {
	Load() ([]byte, error)
	Save([]byte) error
}

type upstashSnapshotStore struct {
	endpoint string
	token    string
	client   *http.Client
}

func newUpstashSnapshotStore(endpoint, token string) (*upstashSnapshotStore, error) {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	token = strings.TrimSpace(token)
	if endpoint == "" || token == "" {
		return nil, errors.New("both Upstash REST URL and token are required")
	}

	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" {
		return nil, errors.New("Upstash REST URL is invalid")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("Upstash REST URL must not contain credentials, a query, or a fragment")
	}
	hostname := parsed.Hostname()
	loopback := hostname == "localhost" || hostname == "127.0.0.1" || hostname == "::1"
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && loopback) {
		return nil, errors.New("Upstash REST URL must use HTTPS")
	}

	return &upstashSnapshotStore{
		endpoint: endpoint,
		token:    token,
		client:   &http.Client{Timeout: 10 * time.Second},
	}, nil
}

func (s *upstashSnapshotStore) Load() ([]byte, error) {
	result, err := s.execute("GET", upstashSnapshotKey)
	if err != nil {
		return nil, err
	}
	if string(result) == "null" {
		return nil, errSnapshotNotFound
	}
	var value string
	if err := json.Unmarshal(result, &value); err != nil {
		return nil, fmt.Errorf("decode Upstash GET response: %w", err)
	}
	return []byte(value), nil
}

func (s *upstashSnapshotStore) Save(data []byte) error {
	result, err := s.execute("SET", upstashSnapshotKey, string(data))
	if err != nil {
		return err
	}
	var status string
	if err := json.Unmarshal(result, &status); err != nil {
		return fmt.Errorf("decode Upstash SET response: %w", err)
	}
	if status != "OK" {
		return fmt.Errorf("unexpected Upstash SET response %q", status)
	}
	return nil
}

func (s *upstashSnapshotStore) execute(command ...string) (json.RawMessage, error) {
	body, err := json.Marshal(command)
	if err != nil {
		return nil, fmt.Errorf("encode Upstash command: %w", err)
	}
	request, err := http.NewRequest(http.MethodPost, s.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create Upstash request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+s.token)
	request.Header.Set("Content-Type", "application/json")

	response, err := s.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("Upstash request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return nil, fmt.Errorf("Upstash returned HTTP %d", response.StatusCode)
	}

	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 32<<20)).Decode(&envelope); err != nil {
		return nil, fmt.Errorf("decode Upstash response: %w", err)
	}
	if envelope.Error != "" {
		return nil, fmt.Errorf("Upstash command failed: %s", envelope.Error)
	}
	if envelope.Result == nil {
		return nil, errors.New("Upstash response is missing a result")
	}
	return envelope.Result, nil
}
