package z_test

import (
	"bytes"
	"encoding/json"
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

// The specification allows three allocations more than decoding alone.
func TestParseAllocations(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector disables the reuse of buffers")
	}
	v := compile[user](t, userSchema)
	plain := testing.AllocsPerRun(200, func() { var u user; json.Unmarshal(userJSON, &u) })
	got := testing.AllocsPerRun(200, func() { v.Parse(userJSON) })
	if got > plain+3 {
		t.Errorf("Parse allocates %v times, encoding/json %v times", got, plain)
	}
}
