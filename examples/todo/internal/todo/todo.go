// Package todo holds the types of the application. It knows nothing about
// HTTP or the database.
package todo

import (
	"context"
	"errors"
	"time"
)

var ErrNotFound = errors.New("todo not found")

type Todo struct {
	ID        int64
	Title     string
	Note      *string
	Done      bool
	DueAt     *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

type New struct {
	Title string
	Note  *string
	DueAt *time.Time
}

// Change is a new value for a field, or no change if Set is false.
type Change[T any] struct {
	Set   bool
	Value T
}

type Update struct {
	Title Change[string]
	Note  Change[*string] // nil removes the note
	Done  Change[bool]
	DueAt Change[*time.Time] // nil removes the date
}

type Filter struct {
	Done   *bool // nil for all
	Before int64 // only smaller IDs; 0 for the first page
	Limit  int
}

// Store keeps todos. Every method only sees the todos of the owner, and
// returns ErrNotFound for those of others.
type Store interface {
	Create(ctx context.Context, owner string, in New) (Todo, error)
	Get(ctx context.Context, owner string, id int64) (Todo, error)
	List(ctx context.Context, owner string, f Filter) ([]Todo, error) // newest first
	Update(ctx context.Context, owner string, id int64, in Update) (Todo, error)
	Delete(ctx context.Context, owner string, id int64) error
}
