package main

import (
	"log"
	"net/http"
	"sync"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/z"
)

type CreateTask struct {
	Title    string  `json:"title"`
	Priority int     `json:"priority"`
	Note     *string `json:"note"` // a pointer: may be missing
}

type Task struct {
	ID       int64   `json:"id"`
	Title    string  `json:"title"`
	Priority int     `json:"priority"`
	Note     *string `json:"note,omitzero"`
	Done     bool    `json:"done"`
}

type TaskID struct {
	ID int64 `json:"id"`
}

// The fields come from the struct. Only rules have to be written.
var CreateTaskSchema = z.For(func(t *CreateTask, r *z.Rules) {
	r.String(&t.Title).Trim().Min(3, "Title is too short").Max(100)
	r.Int(&t.Priority).Min(1).Max(5).Default(3)
	r.String(&t.Note).Max(500)
})

var ErrTaskNotFound = goflow.NewError(http.StatusNotFound, "task_not_found", "Task not found")

func newAPI() *goflow.Router {
	var (
		mu    sync.Mutex
		tasks []Task
	)

	createTask := goflow.Procedure().
		Summary("Create a task").
		Input(CreateTaskSchema).
		Output(z.For[Task]()).
		Status(http.StatusCreated).
		Handler(func(ctx *goflow.Context, in CreateTask) (Task, error) {
			mu.Lock()
			defer mu.Unlock()
			task := Task{ID: int64(len(tasks) + 1), Title: in.Title, Priority: in.Priority, Note: in.Note}
			tasks = append(tasks, task)
			return task, nil
		})

	getTask := goflow.Procedure().
		Summary("Get a task").
		Input(z.For[TaskID]()). // id comes from the path
		Output(z.For[Task]()).
		Errors(ErrTaskNotFound).
		Handler(func(ctx *goflow.Context, in TaskID) (Task, error) {
			mu.Lock()
			defer mu.Unlock()
			if in.ID < 1 || in.ID > int64(len(tasks)) {
				return Task{}, ErrTaskNotFound
			}
			return tasks[in.ID-1], nil
		})

	api := goflow.New(goflow.WithOpenAPI(goflow.OpenAPIConfig{
		Path: "/openapi.json", Title: "Tasks API", Version: "1.0.0",
	}))
	api.POST("/tasks", createTask)
	api.GET("/tasks/:id", getTask)
	return api
}

func main() {
	api := newAPI()
	// Reports every mistake in routes and schemas before the server starts.
	if err := api.Finalize(); err != nil {
		log.Fatal(err)
	}
	log.Fatal(http.ListenAndServe(":8080", api))
}
