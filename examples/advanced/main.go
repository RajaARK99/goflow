package main

import (
	"fmt"
	"time"

	"github.com/RajaARK99/goflow/z"
)

type Booking struct {
	StartsAt time.Time `json:"startsAt"`
	EndsAt   time.Time `json:"endsAt"`
	Note     *string   `json:"note"`
}

type Category struct {
	Name     string     `json:"name"`
	Children []Category `json:"children"`
}

var BookingSchema = z.Object(
	z.Field("startsAt", z.ISODateTimeOffset()),
	z.Field("endsAt", z.ISODateTimeOffset()),
	z.Field("note", z.String().Max(500).Nullable()),
).Refine(func(b Booking) bool { return b.EndsAt.After(b.StartsAt) }, "must be after startsAt").Path("endsAt")

// Lazy breaks the initialization cycle of a recursive schema.
var CategorySchema *z.ObjectSchema

func init() {
	CategorySchema = z.Object(
		z.Field("name", z.String().Min(1)),
		z.Field("children", z.Array(z.Lazy(func() z.Schema { return CategorySchema })).Max(50)),
	).Meta(z.Meta{ID: "Category"})
}

func main() {
	bookings, err := z.Compile[Booking](BookingSchema)
	if err != nil {
		panic(err)
	}
	b, err := bookings.Parse([]byte(`{"startsAt":"2027-01-01T10:00:00Z","endsAt":"2027-01-01T11:00:00Z","note":null}`))
	fmt.Println(b.EndsAt, err)

	if _, err := z.Compile[Category](CategorySchema); err != nil {
		panic(err)
	}
}
