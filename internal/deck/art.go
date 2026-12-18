// Package deck renders the player dashboard and offline demo.
package deck

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand"
	"strings"
)

// The two displays share a miniature pixel-art panorama. The text mode
// samples it at two pixels per cell. Neither display fetches any assets.
var letters = map[rune][7]int{
	'A': {14, 17, 17, 31, 17, 17, 17}, 'F': {31, 16, 16, 30, 16, 16, 16},
	'T': {31, 4, 4, 4, 4, 4, 4}, 'E': {31, 16, 16, 30, 16, 16, 31},
	'R': {30, 17, 17, 30, 20, 18, 17}, 'B': {30, 17, 17, 30, 17, 17, 30},
	'U': {17, 17, 17, 17, 17, 17, 14}, 'D': {30, 17, 17, 17, 17, 17, 30},
}

func panorama() *image.RGBA {
	const w, h = 400, 60
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewSource(7))
	rect := func(x, y, width, height, rgb int) {
		c := color.RGBA{byte(rgb >> 16), byte(rgb >> 8), byte(rgb), 255}
		for j := y; j < y+height; j++ {
			for i := x; i < x+width; i++ {
				m.SetRGBA(i, j, c)
			}
		}
	}
	sky := []int{0x110f2c, 0x23144d, 0x372062, 0x612483, 0x983286, 0xbd407e, 0xee647c, 0xff9b69, 0xffce79}
	for y := 0; y < h; y++ {
		rect(0, y, w, 1, sky[min(8, y/5)])
	}
	for range 137 {
		rect(r.Intn(w), r.Intn(29), 1, 1, []int{0xf9b6d5, 0xad72d2, 0x604692}[r.Intn(3)])
	}
	for _, x := range []int{14, 75, 145, 209, 247, 308, 379} {
		y := r.Intn(18) + 4
		rect(x, y-2, 1, 5, 0xb588ea)
		rect(x-1, y, 3, 1, 0xffeecc)
	}
	for y := 9; y <= 45; y++ {
		half := int(math.Sqrt(float64(18*18 - (y-27)*(y-27))))
		if y < 28 || y%4 != 0 {
			rect(278-half, y, 2*half+1, 1, []int{0xffedaa, 0xffcb76, 0xff9862, 0xff7372}[(y-9)/10])
		}
	}
	for i, col := range []int{0x713673, 0x46255c, 0x251744} {
		for x := 0; x < w; x++ {
			u := float64(x + 43*i)
			ridge := int(4*math.Sin(u*.123) + 3*math.Cos(u*.051) + 1.5*math.Sin(u*.31))
			y := min(44, 26+i*6+ridge+max(0, 18-abs(x-278)/2)+r.Intn(2))
			rect(x, y, 1, h-y, col)
		}
	}
	rect(0, 44, w, 16, 0x34235a)
	for i := 0; i < 260; i++ {
		rect(r.Intn(w), 44+r.Intn(16), 1+r.Intn(14), 1, []int{0x603272, 0x252056, 0x99457a}[i%3])
	}
	for i := 0; i < 44; i++ {
		rect(270+r.Intn(18), 44+r.Intn(16), 2+r.Intn(12), 1, []int{0xffb561, 0xf56373, 0xeb518d}[i%3])
	}
	const ink = 0x100e29
	for x := 0; x < w; x++ {
		y := int(39 + float64(x)/13 + 2*math.Sin(float64(x)/13))
		if x > 310 {
			y = 39 + abs(x-341)/4
		}
		rect(x, y, 1, h-y, ink)
		if r.Intn(6) == 0 && (x < 190 || x > 310) {
			height := r.Intn(13) + 4
			for j := 0; j < height; j++ {
				k := j / 4
				rect(x-k, y-height+j, 2*k+1, 1, ink)
			}
		}
	}
	// The station on the ridge.
	for i := 0; i < 32; i++ {
		b := i / 5
		for _, s := range []int{-1, 1} {
			rect(342+s*b, 9+i, 2, 1, ink)
		}
		if i%5 == 0 {
			rect(342-b, 9+i, 2*b+1, 1, ink)
		}
		rect(342+int(float64(b)*math.Sin(float64(i)*.65)), 9+i, 1, 1, ink)
	}
	rect(342, 4, 2, 8, ink)
	rect(341, 6, 4, 3, 0xff4678)
	rect(342, 6, 2, 2, 0xffffbf)
	for _, radius := range []int{7, 12, 17} {
		for j := -7; j <= 7; j++ {
			a := float64(j) / 12
			for _, s := range []int{-1, 1} {
				rect(342+int(float64(s*radius)*math.Cos(a)), 8+int(float64(radius)*math.Sin(a)), 2, 1, 0xffbc95)
			}
		}
	}
	rect(352, 33, 14, 10, ink)
	for _, x := range []int{354, 359, 362} {
		rect(x, 35, 2, 2, 0xffb85c)
	}
	for i, c := range "AFTERBAUD" {
		for y, row := range letters[c] {
			for x := 0; x < 5; x++ {
				if row&(16>>x) == 0 {
					continue
				}
				a, b := 15+i*21+x*3-y, 10+y*3
				rect(a+1, b+2, 4, 4, ink)
				rect(a, b, 4, 3, []int{0xfff5d6, 0xfff5d6, 0xffe6b3, 0xffd797, 0xffb774, 0xff9868, 0xff796d}[y])
			}
		}
	}
	return m
}
func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func banner(graphics bool) string { return sizedBanner(graphics, 80) }

func sizedBanner(graphics bool, width int) string {
	m := panorama()
	var out strings.Builder
	if graphics {
		var data bytes.Buffer
		png.Encode(&data, m)
		raw := base64.StdEncoding.EncodeToString(data.Bytes())
		params := fmt.Sprintf("a=T,q=2,f=100,i=1907,c=%d,r=6,C=1,", width)
		for len(raw) > 0 {
			n := min(4096, len(raw))
			more := 0
			if len(raw) > n {
				more = 1
			}
			fmt.Fprintf(&out, "\x1b_G%sm=%d;%s\x1b\\", params, more, raw[:n])
			params = "q=2,"
			raw = raw[n:]
		}
	} else {
		// An ANSI interpretation with a text wordmark.
		index := func(x, y int) int {
			p := m.RGBAAt((2*x+1)*200/width, y*5+2)
			return 16 + 36*(int(p.R)/43) + 6*(int(p.G)/43) + int(p.B)/43
		}
		for y := 0; y < 12; y += 2 {
			fmt.Fprintf(&out, "\x1b[%d;1H", y/2+1)
			for x := 0; x < width; x++ {
				fmt.Fprintf(&out, "\x1b[38;5;%d;48;5;%dm▀", index(x, y), index(x, y+1))
			}
		}
		out.WriteString("\x1b[2;2H\x1b[48;5;17;38;5;223;1m                                          ")
		out.WriteString("\x1b[3;2H   A F T E R B A U D    //   COMPANION    ")
		out.WriteString("\x1b[4;2H\x1b[38;5;212m   ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━   ")
	}
	return out.String() + "\x1b[0m"
}
