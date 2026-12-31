// Package payload has the data and the checks that all contestants share, so
// that they do the same work.
package payload

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"unicode/utf8"

	"github.com/RajaARK99/goflow/z"
)

// Order is the input and the output.
type Order struct {
	Customer string `json:"customer"`
	Email    string `json:"email"`
	Note     string `json:"note"`
	Items    []Item `json:"items"`
}

// Item is a line of an order.
type Item struct {
	SKU   string  `json:"sku"`
	Count int     `json:"count"`
	Price float64 `json:"price"`
	Gift  bool    `json:"gift"`
}

// The rules, which Schema, StructSchema, and Check share.
const (
	minCustomer, maxCustomer = 2, 100
	maxNote                  = 500
	minSKU, maxSKU           = 3, 20
	minCount, maxCount       = 1, 1000
	minItems                 = 1

	// For the values that New makes.
	prices = 500
	cents  = 0.25
)

// Schema describes Order for Goflow.
var Schema = z.Object(
	z.Field("customer", z.String().Min(minCustomer).Max(maxCustomer)),
	z.Field("email", z.Email()),
	z.Field("note", z.String().Max(maxNote)),
	z.Field("items", z.Array(z.Object(
		z.Field("sku", z.String().Min(minSKU).Max(maxSKU)),
		z.Field("count", z.Int().Min(minCount).Max(maxCount)),
		z.Field("price", z.Number().Min(0)),
		z.Field("gift", z.Bool()),
	)).Min(minItems)),
)

// StructSchema is Schema, made from the structs.
var StructSchema = z.For(func(o *Order, r *z.Rules) {
	r.String(&o.Customer).Min(minCustomer).Max(maxCustomer)
	r.Field(&o.Email, z.Email())
	r.String(&o.Note).Max(maxNote)
	r.Field(&o.Items, z.Array(z.For(func(i *Item, r *z.Rules) {
		r.String(&i.SKU).Min(minSKU).Max(maxSKU)
		r.Int(&i.Count).Min(minCount).Max(maxCount)
		r.Number(&i.Price).Min(0)
	})).Min(minItems))
})

var email = regexp.MustCompile(`^(?:[A-Za-z0-9_'+\-]+\.)*[A-Za-z0-9_'+\-]*[A-Za-z0-9_+-]@(?:[A-Za-z0-9][A-Za-z0-9\-]*\.)+[A-Za-z]{2,}$`)

// Check applies the rules of Schema by hand, as an application without a
// schema library would.
func (o *Order) Check() error {
	if n := utf8.RuneCountInString(o.Customer); n < minCustomer || n > maxCustomer {
		return errors.New("customer")
	}
	if !email.MatchString(o.Email) {
		return errors.New("email")
	}
	if utf8.RuneCountInString(o.Note) > maxNote {
		return errors.New("note")
	}
	if len(o.Items) < 1 {
		return errors.New("items")
	}
	for i := range o.Items {
		it := &o.Items[i]
		if n := utf8.RuneCountInString(it.SKU); n < minSKU || n > maxSKU || it.Count < minCount || it.Count > maxCount || it.Price < 0 {
			return errors.New("item")
		}
	}
	return nil
}

// Decode reads and checks an order by hand. It refuses unknown fields, but,
// unlike Goflow, it accepts duplicate and differently cased names and does
// not notice missing booleans and numbers.
func Decode(data []byte) (Order, error) {
	var o Order
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&o); err != nil {
		return o, err
	}
	if _, err := d.Token(); err != io.EOF {
		return o, errors.New("trailing data")
	}
	return o, o.Check()
}

// New returns an order whose JSON form has about size bytes.
func New(size int) Order {
	o := Order{Customer: "Ada Lovelace", Email: "ada@example.com"}
	for i := 0; ; i++ {
		o.Items = append(o.Items, Item{SKU: fmt.Sprintf("SKU-%05d", i), Count: i%maxCount + 1, Price: float64(i%prices) + cents, Gift: i%2 == 0})
		if len(JSON(o)) >= size {
			return o
		}
	}
}

// JSON encodes v.
func JSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
