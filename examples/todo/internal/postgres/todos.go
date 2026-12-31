package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"example.com/todo-api/internal/todo"
)

const columns = `id, title, note, done, due_at, created_at, updated_at`

// Todos is a todo.Store.
type Todos struct{ db *pgxpool.Pool }

var _ todo.Store = (*Todos)(nil)

func NewTodos(db *pgxpool.Pool) *Todos { return &Todos{db} }

func (s *Todos) Create(ctx context.Context, owner string, in todo.New) (todo.Todo, error) {
	return s.one(ctx, `
		INSERT INTO todos (owner_id, title, note, due_at)
		VALUES ($1, $2, $3, $4)
		RETURNING `+columns,
		owner, in.Title, in.Note, in.DueAt)
}

func (s *Todos) Get(ctx context.Context, owner string, id int64) (todo.Todo, error) {
	return s.one(ctx, `SELECT `+columns+` FROM todos WHERE owner_id = $1 AND id = $2`, owner, id)
}

func (s *Todos) List(ctx context.Context, owner string, f todo.Filter) ([]todo.Todo, error) {
	rows, err := s.db.Query(ctx, `
		SELECT `+columns+` FROM todos
		WHERE owner_id = $1
		  AND ($2::boolean IS NULL OR done = $2)
		  AND ($3::bigint = 0 OR id < $3)
		ORDER BY id DESC
		LIMIT $4`,
		owner, f.Done, f.Before, f.Limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[todo.Todo])
}

func (s *Todos) Update(ctx context.Context, owner string, id int64, in todo.Update) (todo.Todo, error) {
	return s.one(ctx, `
		UPDATE todos SET
			title  = CASE WHEN $3 THEN $4 ELSE title END,
			note   = CASE WHEN $5 THEN $6 ELSE note END,
			done   = CASE WHEN $7 THEN $8 ELSE done END,
			due_at = CASE WHEN $9 THEN $10 ELSE due_at END,
			updated_at = now()
		WHERE owner_id = $1 AND id = $2
		RETURNING `+columns,
		owner, id,
		in.Title.Set, in.Title.Value,
		in.Note.Set, in.Note.Value,
		in.Done.Set, in.Done.Value,
		in.DueAt.Set, in.DueAt.Value)
}

func (s *Todos) Delete(ctx context.Context, owner string, id int64) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM todos WHERE owner_id = $1 AND id = $2`, owner, id)
	if err == nil && tag.RowsAffected() == 0 {
		return todo.ErrNotFound
	}
	return err
}

func (s *Todos) one(ctx context.Context, sql string, args ...any) (todo.Todo, error) {
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return todo.Todo{}, err
	}
	t, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[todo.Todo])
	if errors.Is(err, pgx.ErrNoRows) {
		return todo.Todo{}, todo.ErrNotFound
	}
	return t, err
}
