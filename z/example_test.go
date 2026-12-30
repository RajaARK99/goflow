package z_test

import (
	"errors"
	"fmt"

	"github.com/RajaARK99/goflow/z"
)

func Example() {
	type Signup struct {
		Name string `json:"name"`
		Age  *int   `json:"age"`
	}
	signups, err := z.Compile[Signup](z.Object(
		z.Field("name", z.String("Name must be text").Min(2, "Name is too short")),
		z.Field("age", z.Int().Min(18).Error(func(iss z.Issue) string {
			return fmt.Sprintf("You must be %v or older", iss.Minimum)
		}).Optional()),
	))
	if err != nil {
		panic(err)
	}

	s, err := signups.Parse([]byte(`{"name":"Ada"}`))
	fmt.Println(s.Name, err)

	_, err = signups.Parse([]byte(`{"name":"A","age":12}`))
	if ze, ok := errors.AsType[*z.Error](err); ok {
		fmt.Println(ze.Pretty())
	}
	// Output:
	// Ada <nil>
	// ✖ Name is too short
	//   → at name
	// ✖ You must be 18 or older
	//   → at age
}
