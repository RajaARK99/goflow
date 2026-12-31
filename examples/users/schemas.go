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

	CreateUserSchema = z.For(func(u *CreateUserInput, r *z.Rules) {
		r.String(&u.Name).Trim().Min(2).Max(100)
		r.Field(&u.Email, z.Email("Enter a valid email address"))
		r.Int(&u.Age).Min(18).Max(150)
		r.Field(&u.Role, RoleSchema.Default("member"))
	}).Meta(z.Meta{ID: "CreateUser"})

	// id comes from the path because the route declares :id. expand comes
	// from the query because the method is GET. traceId is assigned to a
	// header where the schema is used.
	GetUserSchema = z.For(func(in *GetUserInput, r *z.Rules) {
		r.Int(&in.ID).Min(1)
		r.Bool(&in.Expand).Default(false)
		r.String(&in.TraceID).Default("")
	})

	// The other fields need no line: their types say enough.
	UserSchema = z.For(func(u *User, r *z.Rules) {
		r.Field(&u.Email, z.Email())
		r.Field(&u.Role, RoleSchema)
	}).Meta(z.Meta{ID: "User"})
)
