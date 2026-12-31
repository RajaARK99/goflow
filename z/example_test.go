package z_test

import (
	"errors"
	"fmt"
	"math"
	"time"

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

func ExampleFor_tags() {
	type Signup struct {
		Name string `json:"name" z:"trim, min=2 'Name is too short'"`
		Role string `json:"role" z:"enum=admin|member, default=member"`
	}
	signups, err := z.Compile[Signup](z.For[Signup]())
	if err != nil {
		panic(err)
	}
	s, err := signups.Parse([]byte(`{"name":" Ada "}`))
	fmt.Println(s, err)
	_, err = signups.Parse([]byte(`{"name":"A"}`))
	fmt.Println(err)
	// Output:
	// {Ada member} <nil>
	// at name: Name is too short
}

type shape interface{ area() float64 }

type circle struct {
	Kind string  `json:"kind" z:"literal=circle"`
	R    float64 `json:"r"`
}

type square struct {
	Kind string  `json:"kind" z:"literal=square"`
	Side float64 `json:"side"`
}

func (c circle) area() float64 { return math.Pi * c.R * c.R }
func (s square) area() float64 { return s.Side * s.Side }

func ExampleDiscriminatedUnion() {
	shapes, err := z.Compile[[]shape](z.Array(z.DiscriminatedUnion[shape]("kind", []z.VariantDef{
		z.Variant[circle](z.For[circle]()),
		z.Variant[square](z.For[square]()),
	})))
	if err != nil {
		panic(err)
	}
	list, err := shapes.Parse([]byte(`[{"kind":"square","side":3},{"kind":"circle","r":1}]`))
	fmt.Printf("%T %T %v\n", list[0], list[1], err)
	fmt.Println(list[0].area())
	// Output:
	// z_test.square z_test.circle <nil>
	// 9
}

func ExampleTransform() {
	type Job struct {
		Wait time.Duration `json:"wait"`
	}
	jobs, err := z.Compile[Job](z.For(func(j *Job, r *z.Rules) {
		r.Field(&j.Wait, z.Transform(z.String(), time.ParseDuration, "Enter a duration such as 1h30m"))
	}))
	if err != nil {
		panic(err)
	}
	job, err := jobs.Parse([]byte(`{"wait":"90s"}`))
	fmt.Println(job.Wait, err)
	_, err = jobs.Parse([]byte(`{"wait":"soon"}`))
	fmt.Println(err)
	// Output:
	// 1m30s <nil>
	// at wait: Enter a duration such as 1h30m
}
