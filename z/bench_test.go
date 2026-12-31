package z_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/RajaARK99/goflow/z"
)

var userJSON = []byte(`{"name":"Al","email":"a@b.co","age":20,"role":"admin","note":"hello"}`)

func BenchmarkParse(b *testing.B) {
	// About 1 KB, the size for which the specification sets a target.
	list := append(append([]byte("["), bytes.Repeat(append(userJSON, ','), 14)...), append(userJSON, ']')...)
	one, many := compile[user](b, userSchema), compile[[]user](b, z.Array(userSchema))
	b.Run("small/encoding-json", func(b *testing.B) { benchmarkDecode(b, userJSON, json.Unmarshal) })
	b.Run("small/z", func(b *testing.B) {
		benchmarkDecode(b, userJSON, func(data []byte, dst any) (err error) { *dst.(*user), err = one.Parse(data); return })
	})
	b.Run("1KB/encoding-json", func(b *testing.B) { benchmarkDecode(b, list, json.Unmarshal, true) })
	b.Run("1KB/z", func(b *testing.B) {
		benchmarkDecode(b, list, func(data []byte, dst any) (err error) { *dst.(*[]user), err = many.Parse(data); return }, true)
	})
	invalid := []byte(`{"name":"A","email":"x"}`)
	b.Run("small/invalid", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := one.Parse(invalid); err == nil {
				b.Fatal("accepted")
			}
		}
	})
}

func benchmarkDecode(b *testing.B, data []byte, decode func([]byte, any) error, many ...bool) {
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		var into any = new(user)
		if many != nil {
			into = new([]user)
		}
		if err := decode(data, into); err != nil {
			b.Fatal(err)
		}
	}
}

// The specification allows three allocations more than decoding alone. Every
// round has new texts, because encoding/json remembers short ones.
func TestParseAllocations(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector disables the reuse of buffers")
	}
	const rounds = 200
	v := compile[user](t, userSchema)
	measure := func(decode func(data []byte)) float64 {
		var inputs [][]byte
		for i := range rounds + 1 { // one to warm up
			inputs = append(inputs, fmt.Appendf(nil, `{"name":"a%d","email":"a%d@b.co","age":20,"role":"admin","note":"hello %d"}`, i, i, i))
		}
		return testing.AllocsPerRun(rounds, func() {
			decode(inputs[0])
			inputs = inputs[1:]
		})
	}
	plain := measure(func(data []byte) { var u user; json.Unmarshal(data, &u) })
	got := measure(func(data []byte) {
		if _, err := v.Parse(data); err != nil {
			t.Error(err)
		}
	})
	if got > plain+3 {
		t.Errorf("Parse allocates %v times, encoding/json %v times", got, plain)
	}
	t.Logf("Parse allocates %v times, encoding/json %v times", got, plain)
}
