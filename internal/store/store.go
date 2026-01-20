package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"lumaprints/shipnitro/tools/artisan-runner/internal/app"
)

type Store struct {
	mu   sync.Mutex
	path string
}

type state struct {
	Tasks []app.Task `json:"tasks"`
}

func New(path string) *Store {
	return &Store{path: path}
}

func (s *Store) Load() ([]app.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	b, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var st state
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, err
	}
	return st.Tasks, nil
}

func (s *Store) Save(tasks []app.Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	st := state{Tasks: tasks}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, b, 0o644)
}
