package captcha

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func encodePNG(t *testing.T, img image.Image) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestFindsSolidGap(t *testing.T) {
	const (
		bigW, bigH = 400, 200
		gapX, gapW = 220, 60
		gapY, gapH = 40, 60
	)

	big := image.NewNRGBA(image.Rect(0, 0, bigW, bigH))
	// Deterministic noise on the background, avoiding the gap's quantized color.
	var state uint32 = 12345
	next := func() uint8 {
		state = state*1664525 + 1013904223
		return uint8(state >> 24)
	}
	for y := 0; y < bigH; y++ {
		for x := 0; x < bigW; x++ {
			r := next() % 100
			g := next() % 100
			b := next() % 100
			if x >= gapX && x < gapX+gapW && y >= gapY && y < gapY+gapH {
				r, g, b = 200, 200, 200
			}
			big.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
		}
	}

	small := image.NewNRGBA(image.Rect(0, 0, 80, 160))
	bigB64 := encodePNG(t, big)
	smallB64 := encodePNG(t, small)

	offset, err := MatchSliderOffset(smallB64, bigB64)
	if err != nil {
		t.Fatalf("MatchSliderOffset error: %v", err)
	}
	if offset < gapX || offset >= gapX+gapW {
		t.Fatalf("offset = %d, want within [%d, %d)", offset, gapX, gapX+gapW)
	}
}

func TestRejectsBadBase64(t *testing.T) {
	_, err := MatchSliderOffset("not-valid-base64!!!", "")
	if err == nil {
		t.Fatal("expected error for bad base64")
	}
	if !strings.Contains(err.Error(), "base64") {
		t.Fatalf("error = %q, want it to contain base64", err.Error())
	}
}
