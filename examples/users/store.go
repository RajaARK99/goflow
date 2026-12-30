package main

import (
	"context"
	"sync"
)

// memoryStore keeps users in memory. A real application uses a database.
type memoryStore struct {
	mu    sync.Mutex
	users map[int64]User
	last  int64
}

func newMemoryStore() *memoryStore { return &memoryStore{users: map[int64]User{}} }

func (s *memoryStore) User(_ context.Context, id int64) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	if !ok {
		return User{}, errNoRows
	}
	return u, nil
}

func (s *memoryStore) Create(_ context.Context, in CreateUserInput) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last++
	u := User{ID: s.last, Name: in.Name, Email: in.Email, Age: in.Age, Role: in.Role}
	s.users[u.ID] = u
	return u, nil
}

func (s *memoryStore) Delete(_ context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.users, id)
	return nil
}
