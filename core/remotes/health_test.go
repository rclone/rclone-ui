package remotes

import (
	"math"
	"testing"
)

func TestClampFree(t *testing.T) {
	n := func(v int64) *int64 { return &v }
	for _, c := range []struct {
		name              string
		total, used, free *int64
		want              *int64
	}{
		{"over quota, unsigned math (Dropbox, Mega)", n(2 << 30), n(4 << 30), n(math.MaxInt64), n(0)},
		{"over quota, signed math", n(2 << 30), n(4 << 30), n(-2 << 30), n(0)},
		{"normal", n(100), n(40), n(60), n(60)},
		{"Drive: used counts only Drive files", n(100), n(40), n(10), n(10)},
		{"negative without a total", nil, n(40), n(-5), n(0)},
		{"no total", nil, n(40), n(60), n(60)},
	} {
		got := clampFree(&Quota{Total: c.total, Used: c.used, Free: c.free}).Free
		if *got != *c.want {
			t.Errorf("%s: free %d, want %d", c.name, *got, *c.want)
		}
	}
	if clampFree(nil) != nil {
		t.Error("nil quota changed")
	}
}
