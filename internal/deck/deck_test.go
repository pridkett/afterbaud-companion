package deck

import (
	"strings"
	"testing"
)

func TestDemo(t *testing.T) {
	d := demo{}
	for _, k := range []byte("   mmm 2     3x") {
		d.key(k)
		if !strings.Contains(d.render(), "OFFLINE DEMO") {
			t.Fatal("missing demo label")
		}
	}
	if d.tab != 0 || d.mode != 3 || d.key('q') {
		t.Fatal("disconnect or quit")
	}
	if strings.Contains(banner(false), "\x1b_G") || !strings.Contains(banner(true), "\x1b_G") {
		t.Fatal("graphics selection")
	}
}
