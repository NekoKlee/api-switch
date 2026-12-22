package winframe

import (
	"golang.org/x/sys/windows"
	"testing"
)

func TestHit(t *testing.T) {
	safe := []Rect{{300, 0, 500, 40}, {600, 0, 800, 40}}
	for _, dpi := range []uintptr{96, 120, 144} {
		px := func(v int32) int32 { return v * int32(dpi) / 96 }
		for _, p := range [][3]int32{{3, 4, 13}, {798, 4, 14}, {4, 598, 16}, {798, 598, 17}, {4, 55, 10}, {798, 50, 11}, {90, 5, 12}, {90, 597, 15}, {150, 20, 2}, {320, 16, 1}, {605, 25, 1}, {740, 25, 1}, {150, 40, 1}} {
			if got := hit(px(p[0]), px(p[1]), px(800), px(600), dpi, false, safe); got != uintptr(p[2]) {
				t.Errorf("dpi %d %v -> %d", dpi, p, got)
			}
		}
		if hit(px(799), 1, px(800), px(600), dpi, true, safe) != htClient || hit(80, 20, 800, 600, dpi, false, nil) != htClient {
			t.Fatal("controls not safe")
		}
	}
}
func TestWorkArea(t *testing.T) {
	m := monitorInfo{Monitor: windows.Rect{Left: -1920, Top: -80, Bottom: 1000}, Work: windows.Rect{Left: -1880, Top: -60, Bottom: 952}}
	if m.limits() != [2]point{{1880, 1012}, {40, 20}} {
		t.Fatal(m.limits())
	}
}
