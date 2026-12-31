// Package z is a schema library modelled on Zod v4. A schema describes JSON
// data, checks it, and explains what is wrong with it:
//
//	var User = z.Object(
//		z.Field("name", z.String("Name must be text").Min(2, "Name is too short")),
//		z.Field("email", z.Email()),
//		z.Field("age", z.Int().Min(18).Optional()),
//	)
//
// [Compile] connects a schema to a Go type and reports every mismatch:
//
//	users, err := z.Compile[CreateUser](User)
//	...
//	user, err := users.Parse(body)
//
// [For] takes the fields from the Go type, so that only rules have to be
// written:
//
//	var User = z.For(func(u *CreateUser, r *z.Rules) {
//		r.String(&u.Name, "Name must be text").Min(2, "Name is too short")
//		r.Field(&u.Email, z.Email())
//		r.Int(&u.Age).Min(18)
//	})
//
// Schemas are immutable: every method returns a changed copy. Methods never
// panic on a mistake such as an invalid pattern; Compile reports it.
//
// # Messages
//
// Constructors and rules take an optional message. The Error method sets the
// message of the most recent rule, or of the schema if no rule precedes it,
// and accepts text or a function. For each problem, the first of these that
// gives a message wins: the rule, the schema, [WithMessages], the built-in
// English text.
//
// # Differences from Zod
//
//   - Go types are written by hand; nothing corresponds to z.infer.
//   - Object rejects unknown keys, like z.strictObject. Use Strip or Loose.
//   - Fields are an ordered list instead of a map.
//   - Changes to a value keep its type: Trim, ToLowerCase, and ToUpperCase.
//     [Transform] is a function, stores the result in another type, and works
//     for input only. There is no pipe or coerce.
//   - A default must satisfy its own schema.
//   - URL requires a host for http and https and refuses white space inside.
//   - Case changes follow Go: "ß" has no upper case.
//   - Refinements are synchronous. They may be called more than once for the
//     same value, so they should not change anything. A panic in one is not
//     recovered.
//   - At most 100 issues are reported.
package z
