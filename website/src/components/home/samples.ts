/** The code of the home page. The Go parts are from examples/, where they are compiled. */

export const heroCode = `type CreateTask struct {
	Title    string \`json:"title"\`
	Priority int    \`json:"priority"\`
}

var CreateTaskSchema = z.For(func(t *CreateTask, r *z.Rules) {
	r.String(&t.Title).Trim().Min(3, "Title is too short")
	r.Int(&t.Priority).Min(1).Max(5).Default(3)
})`;

export interface Sample {
  name: string;
  text: string;
  left: { title: string; lang: string; code: string };
  right: { title: string; lang: string; code: string };
}

export const samples: Sample[] = [
  {
    name: "A request",
    text: "The handler gets a filled struct. The priority was left out, so it has its default.",
    left: {
      title: "main.go",
      lang: "go",
      code: `createTask := goflow.Procedure().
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

api.POST("/tasks", createTask)`,
    },
    right: {
      title: "POST /tasks",
      lang: "json",
      code: `// you send
{ "title": "Write docs" }

// 201 Created
{
  "id": 1,
  "title": "Write docs",
  "priority": 3,
  "done": false
}`,
    },
  },
  {
    name: "A bad request",
    text: "It never reaches your code. The answer lists every problem, in your words.",
    left: {
      title: "main.go",
      lang: "go",
      code: `var CreateTaskSchema = z.For(func(t *CreateTask, r *z.Rules) {
	r.String(&t.Title).Trim().Min(3, "Title is too short").Max(100)
	r.Int(&t.Priority).Min(1).Max(5).Default(3)
	r.String(&t.Note).Max(500)
})`,
    },
    right: {
      title: "POST /tasks",
      lang: "json",
      code: `// you send
{ "title": "x", "priority": 9 }

// 422, shortened
{
  "code": "validation_failed",
  "errors": [
    {
      "path": ["title"],
      "message": "Title is too short"
    },
    {
      "path": ["priority"],
      "message": "Too big: expected number to be <=5"
    }
  ]
}`,
    },
  },
  {
    name: "The document",
    text: "Rules, defaults, and errors appear in the OpenAPI document by themselves.",
    left: {
      title: "main.go",
      lang: "go",
      code: `api := goflow.New(goflow.WithOpenAPI(goflow.OpenAPIConfig{
	Path: "/openapi.json", Title: "Tasks API", Version: "1.0.0",
}))
api.POST("/tasks", createTask)
api.GET("/tasks/:id", getTask)`,
    },
    right: {
      title: "GET /openapi.json, shortened",
      lang: "json",
      code: `{
  "type": "object",
  "properties": {
    "title": {
      "type": "string",
      "minLength": 3,
      "maxLength": 100
    },
    "priority": {
      "type": "integer",
      "minimum": 1,
      "maximum": 5,
      "default": 3
    }
  },
  "required": ["title"]
}`,
    },
  },
  {
    name: "A login",
    text: "One function checks the token. The handler gets your own user type.",
    left: {
      title: "users.go",
      lang: "go",
      code: `var users = auth.Bearer("bearerAuth", func(ctx context.Context, token string) (User, error) {
	user, ok := verify(token)
	if !ok {
		return User{}, auth.ErrInvalid
	}
	return user, nil
})

var profile = goflow.Procedure().
	Auth(users). // checks the token and documents it
	Handler(func(ctx *goflow.Context, _ goflow.None) (User, error) {
		return users.Principal(ctx), nil
	})`,
    },
    right: {
      title: "GET /profile without a token",
      lang: "json",
      code: `// 401 Unauthorized
{
  "title": "Unauthorized",
  "status": 401,
  "detail": "Authentication is required.",
  "code": "unauthenticated"
}`,
    },
  },
];
