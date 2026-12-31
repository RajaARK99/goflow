package httpapi

import (
	"time"

	"github.com/RajaARK99/goflow/z"

	"example.com/todo-api/internal/todo"
)

const (
	maxTitle        = 200
	maxNote         = 2000
	defaultPageSize = 20
	maxPageSize     = 100
)

type todoID struct {
	ID int64 `json:"id"`
}

type createTodo struct {
	Title string     `json:"title"`
	Note  *string    `json:"note"`
	DueAt *time.Time `json:"dueAt"`
}

// In updateTodo, a missing field stays as it is, and null removes the value.
type updateTodo struct {
	ID    int64            `json:"id"`
	Title z.Opt[string]    `json:"title,omitzero"`
	Note  z.Opt[string]    `json:"note,omitzero"`
	Done  z.Opt[bool]      `json:"done,omitzero"`
	DueAt z.Opt[time.Time] `json:"dueAt,omitzero"`
}

type listTodos struct {
	Done   *bool  `json:"done"`
	Cursor *int64 `json:"cursor"`
	Limit  int    `json:"limit"`
}

type todoBody struct {
	ID        int64      `json:"id"`
	Title     string     `json:"title"`
	Note      *string    `json:"note"`
	Done      bool       `json:"done"`
	DueAt     *time.Time `json:"dueAt"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

type todoPage struct {
	Items      []todoBody `json:"items"`
	NextCursor *int64     `json:"nextCursor"` // null on the last page
}

var (
	todoIDSchema = z.For(func(in *todoID, r *z.Rules) {
		r.Int(&in.ID).Min(1)
	})

	createTodoSchema = z.For(func(in *createTodo, r *z.Rules) {
		r.String(&in.Title).Trim().Min(1, "Enter a title").Max(maxTitle, "The title is too long")
		r.String(&in.Note).Max(maxNote)
	}).Meta(z.Meta{ID: "CreateTodo"})

	updateTodoSchema = z.For(func(in *updateTodo, r *z.Rules) {
		r.Int(&in.ID).Min(1)
		r.String(&in.Title).Trim().Min(1, "Enter a title").Max(maxTitle, "The title is too long")
		r.String(&in.Note).Max(maxNote).Nullable()
		r.Field(&in.DueAt, z.ISODateTimeOffset().Nullable())
	}).Refine(func(in updateTodo) bool {
		return in.Title.Set || in.Note.Set || in.Done.Set || in.DueAt.Set
	}, "Change at least one field")

	listTodosSchema = z.For(func(in *listTodos, r *z.Rules) {
		r.Int(&in.Cursor).Min(1)
		r.Int(&in.Limit).Min(1).Max(maxPageSize).Default(defaultPageSize)
	})

	todoSchema = z.For(func(t *todoBody, r *z.Rules) {
		r.String(&t.Note).Nullable()
		r.Field(&t.DueAt, z.ISODateTimeOffset().Nullable())
	}).Meta(z.Meta{ID: "Todo"})

	todoPageSchema = z.For(func(p *todoPage, r *z.Rules) {
		r.Field(&p.Items, z.Array(todoSchema))
		r.Int(&p.NextCursor).Nullable()
	}).Meta(z.Meta{ID: "TodoPage"})
)

func toBody(t todo.Todo) todoBody { return todoBody(t) }

// change turns an optional value that cannot be null into a change.
func change[T any](o z.Opt[T]) todo.Change[T] {
	return todo.Change[T]{Set: o.Set, Value: o.Value}
}

// changeOrRemove does the same for a value that can be null.
func changeOrRemove[T any](o z.Opt[T]) todo.Change[*T] {
	if !o.Set || o.Null {
		return todo.Change[*T]{Set: o.Set}
	}
	return todo.Change[*T]{Set: true, Value: &o.Value}
}
