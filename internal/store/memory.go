package store

import (
	"context"
	"sync"
)

// Memory keeps checks until the program stops.
type Memory struct {
	mu     sync.Mutex
	checks map[string]Check
	keys   map[string]Key
}

func NewMemory() *Memory {
	return &Memory{checks: map[string]Check{}, keys: map[string]Key{}}
}

func (m *Memory) Create(_ context.Context, c Check, k Key) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, used := m.keys[k.Value]; used {
		return ErrKeyUsed
	}
	m.keys[k.Value] = k
	m.checks[c.ID] = c
	return nil
}

func (m *Memory) FindKey(_ context.Context, value string) (Key, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k, ok := m.keys[value]
	if !ok {
		return Key{}, ErrNotFound
	}
	return k, nil
}

func (m *Memory) Get(_ context.Context, id string) (Check, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.checks[id]
	if !ok {
		return Check{}, ErrNotFound
	}
	return c, nil
}

func (m *Memory) Apply(_ context.Context, id string, a Application) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.checks[id]
	if !ok {
		return ErrNotFound
	}
	if c.Application != nil {
		return ErrAlreadyApplied
	}
	c.Application = &a
	m.checks[id] = c
	return nil
}
