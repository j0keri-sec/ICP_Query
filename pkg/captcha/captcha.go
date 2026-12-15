// Package captcha locates the slider gap on a captcha pair.
//
// Rust source: src/rust/src/captcha.rs match_slider_offset.
// Input is the base64 small image and big image. Output is the horizontal offset.
// Model files stay in the repo model_data/ directory.
package captcha

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image/png"
	"sort"
	"strings"
)

// pngDimensions reads the width and height from the PNG IHDR chunk.
func pngDimensions(b []byte) (uint32, uint32, bool) {
	if len(b) < 24 || !bytes.Equal(b[:8], []byte("\x89PNG\r\n\x1a\n")) {
		return 0, 0, false
	}
	if !bytes.Equal(b[12:16], []byte("IHDR")) {
		return 0, 0, false
	}
	w := uint32(b[16])<<24 | uint32(b[17])<<16 | uint32(b[18])<<8 | uint32(b[19])
	h := uint32(b[20])<<24 | uint32(b[21])<<16 | uint32(b[22])<<8 | uint32(b[23])
	if w == 0 || h == 0 {
		return 0, 0, false
	}
	return w, h, true
}

// decodePNGRGB decodes a PNG into a tightly packed RGB8 buffer.
func decodePNGRGB(b []byte) (uint32, uint32, []byte, error) {
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return 0, 0, nil, fmt.Errorf("PNG 解码失败: %w", err)
	}
	bounds := img.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	if w <= 0 || h <= 0 {
		return 0, 0, nil, fmt.Errorf("PNG 尺寸无效")
	}
	rgb := make([]byte, w*h*3)
	i := 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			rgb[i] = byte(r >> 8)
			rgb[i+1] = byte(g >> 8)
			rgb[i+2] = byte(bl >> 8)
			i += 3
		}
	}
	return uint32(w), uint32(h), rgb, nil
}

// MatchSliderOffset finds the solid near-square gap on the big image and
// returns the horizontal offset.
func MatchSliderOffset(smallImageB64, bigImageB64 string) (int, error) {
	smallBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(smallImageB64))
	if err != nil {
		return 0, fmt.Errorf("小图 base64 失败: %w", err)
	}
	bigBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(bigImageB64))
	if err != nil {
		return 0, fmt.Errorf("大图 base64 失败: %w", err)
	}

	sw, sh, ok := pngDimensions(smallBytes)
	if !ok {
		return 0, fmt.Errorf("小图尺寸无效")
	}
	bw, bh, rgb, err := decodePNGRGB(bigBytes)
	if err != nil {
		return 0, err
	}

	w := int(bw / 2)
	h := int(bh / 2)
	if w == 0 || h == 0 {
		return 0, fmt.Errorf("大图尺寸无效")
	}

	minSide32 := int(float32(min(sw, sh)) * 0.25)
	if minSide32 < 1 {
		minSide32 = 1
	}
	minSide := minSide32
	skipLeft := int(sw / 4)
	// 预期缺口面积量级，达到后可提前结束
	goodEnough := (minSide * minSide * 3) / 2

	// 单次下采样 + 量化 → color_id
	colorID := make([]uint32, w*h)
	stride := int(bw) * 3
	for y := 0; y < h; y++ {
		srcRow := (y * 2) * stride
		dstRow := y * w
		for x := 0; x < w; x++ {
			i := srcRow + (x*2)*3
			q0 := (rgb[i] >> 2) << 2
			q1 := (rgb[i+1] >> 2) << 2
			q2 := (rgb[i+2] >> 2) << 2
			colorID[dstRow+x] = uint32(q0) | (uint32(q1) << 8) | (uint32(q2) << 16)
		}
	}

	// 直方图
	counts := make(map[uint32]uint32, 128)
	for _, c := range colorID {
		counts[c]++
	}
	type colorCount struct {
		color uint32
		count uint32
	}
	ranked := make([]colorCount, 0, len(counts))
	for c, n := range counts {
		ranked = append(ranked, colorCount{c, n})
	}
	topN := min(3, len(ranked))
	if topN == 0 {
		return 0, fmt.Errorf("未找到缺口")
	}
	sort.Slice(ranked, func(i, j int) bool {
		return ranked[i].count > ranked[j].count
	})
	top := make([]uint32, topN)
	for i := 0; i < topN; i++ {
		top[i] = ranked[i].color
	}

	bestArea := 0
	bestX := 0
	mask := make([]byte, w*h)
	colRun := make([]int, w*h)

	for _, c := range top {
		for i := 0; i < w*h; i++ {
			if colorID[i] == c {
				mask[i] = 1
			} else {
				mask[i] = 0
			}
		}

		for x := 0; x < w; x++ {
			colRun[x] = int(mask[x])
		}
		for y := 1; y < h; y++ {
			row := y * w
			prev := (y - 1) * w
			for x := 0; x < w; x++ {
				if mask[row+x] != 0 {
					colRun[row+x] = colRun[prev+x] + 1
				} else {
					colRun[row+x] = 0
				}
			}
		}

		for y := minSide; y < h; y++ {
			rowBase := y * w
			x := skipLeft
			for x < w {
				if colRun[rowBase+x] < minSide {
					x++
					continue
				}
				s := x
				for x < w && colRun[rowBase+x] >= minSide {
					x++
				}
				runW := x - s
				runH := colRun[rowBase+s]
				if runH > 0 {
					ratio := float32(runW) / float32(runH)
					area := runW * runH
					if ratio >= 0.7 && ratio < 1.4 && area > bestArea {
						bestArea = area
						bestX = s
						if bestArea >= goodEnough {
							return bestX * 2, nil
						}
					}
				}
			}
		}
	}

	if bestArea == 0 {
		return 0, fmt.Errorf("未找到缺口")
	}
	return bestX * 2, nil
}
