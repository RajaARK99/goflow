package main

import "github.com/RajaARK99/goflow/z"

type Role string

type CreateUserInput struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Age   *int   `json:"age,omitempty"`
	Role  Role   `json:"role"`
}

type GetUserInput struct {
	ID      int64  `json:"id"`
	Expand  bool   `json:"expand"`
	TraceID string `json:"traceId"`
}

type User struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Age   *int   `json:"age,omitempty"`
	Role  Role   `json:"role"`
}

var (
	RoleSchema = z.Enum([]Role{"admin", "member"}).Meta(z.Meta{ID: "Role"})

	CreateUserSchema = z.Object(
		z.Field("name", z.String().Trim().Min(2).Max(100)),
		z.Field("email", z.Email("Enter a valid email address")),
		z.Field("age", z.Int().Min(18).Max(150).Optional()),
		z.Field("role", RoleSchema.Default("member")),
	).Meta(z.Meta{ID: "CreateUser"})

	// id comes from the path because the route declares :id. expand comes
	// from the query because the method is GET. traceId is assigned to a
	// header where the schema is used.
	GetUserSchema = z.Object(
		z.Field("id", z.Int().Min(1)),
		z.Field("expand", z.Bool().Default(false)),
		z.Field("traceId", z.String().Default("")),
	)

	UserSchema = z.Object(
		z.Field("id", z.Int()),
		z.Field("name", z.String()),
		z.Field("email", z.Email()),
		z.Field("age", z.Int().Optional()),
		z.Field("role", RoleSchema),
	).Meta(z.Meta{ID: "User"})
)
