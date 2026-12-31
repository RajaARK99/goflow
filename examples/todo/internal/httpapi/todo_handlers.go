package httpapi

import (
	"net/http"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/auth"

	"example.com/todo-api/internal/todo"
)

type todoHandlers struct {
	todos todo.Store
	users *auth.Scheme[User]
}

func (h todoHandlers) register(g *goflow.RouteGroup) {
	todos := goflow.Procedure().Tags("todos")

	g.POST("/todos", todos.
		Summary("Create a todo").
		Input(createTodoSchema).
		Output(todoSchema).
		Status(http.StatusCreated).
		Handler(h.create))

	g.GET("/todos", todos.
		Summary("List todos, newest first").
		Input(listTodosSchema).
		Output(todoPageSchema).
		Handler(h.list))

	g.GET("/todos/:id", todos.
		Summary("Get a todo").
		Input(todoIDSchema).
		Output(todoSchema).
		Errors(errTodoNotFound).
		Handler(h.get))

	g.PATCH("/todos/:id", todos.
		Summary("Change a todo").
		Input(updateTodoSchema).
		Output(todoSchema).
		Errors(errTodoNotFound).
		Handler(h.update))

	g.DELETE("/todos/:id", todos.
		Summary("Delete a todo").
		Input(todoIDSchema).
		Errors(errTodoNotFound).
		Handler(h.delete))
}

func (h todoHandlers) owner(ctx *goflow.Context) string { return h.users.Principal(ctx).ID }

func (h todoHandlers) create(ctx *goflow.Context, in createTodo) (todoBody, error) {
	t, err := h.todos.Create(ctx.Context(), h.owner(ctx), todo.New(in))
	return toBody(t), err
}

func (h todoHandlers) get(ctx *goflow.Context, in todoID) (todoBody, error) {
	t, err := h.todos.Get(ctx.Context(), h.owner(ctx), in.ID)
	return toBody(t), err
}

func (h todoHandlers) list(ctx *goflow.Context, in listTodos) (todoPage, error) {
	filter := todo.Filter{Done: in.Done, Limit: in.Limit + 1} // one more shows if there is a next page
	if in.Cursor != nil {
		filter.Before = *in.Cursor
	}
	found, err := h.todos.List(ctx.Context(), h.owner(ctx), filter)
	if err != nil {
		return todoPage{}, err
	}

	page := todoPage{Items: make([]todoBody, 0, in.Limit)}
	if len(found) > in.Limit {
		found = found[:in.Limit]
		page.NextCursor = &found[in.Limit-1].ID
	}
	for _, t := range found {
		page.Items = append(page.Items, toBody(t))
	}
	return page, nil
}

func (h todoHandlers) update(ctx *goflow.Context, in updateTodo) (todoBody, error) {
	t, err := h.todos.Update(ctx.Context(), h.owner(ctx), in.ID, todo.Update{
		Title: change(in.Title),
		Note:  changeOrRemove(in.Note),
		Done:  change(in.Done),
		DueAt: changeOrRemove(in.DueAt),
	})
	return toBody(t), err
}

func (h todoHandlers) delete(ctx *goflow.Context, in todoID) (goflow.None, error) {
	return goflow.None{}, h.todos.Delete(ctx.Context(), h.owner(ctx), in.ID)
}
