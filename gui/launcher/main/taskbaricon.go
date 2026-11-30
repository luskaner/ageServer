package main

import (
	"encoding/binary"
	"math"
)

// Overlay icons are drawn instead of shipped: two 32x32 bitmaps are cheaper to
// generate than two more files to keep in step with the application icon, and
// they stay sharp because nothing scales them.
const (
	overlaySize = 32
	// Both badges are a filled circle with a glyph cut out of it in white.
	overlayRadius  = 15.5
	overlayStroke  = 2.1
	overlayOpaque  = 0xff
	overlayTranspr = 0x00
)

// resultOverlayBits returns the image a Windows overlay icon needs: a 32-bit
// bottom-up DIB with an alpha channel, followed by its 1-bit AND mask, exactly as
// CreateIconFromResourceEx expects it. Drawing it here, rather than embedding an
// .ico, is what lets the test cover the pixels without a window.
func resultOverlayBits(overlay taskbarOutcome) []byte {
	const (
		headerSize = 40
		xorSize    = overlaySize * overlaySize * 4
		andStride  = overlaySize / 8
		andSize    = andStride * overlaySize
	)
	bits := make([]byte, headerSize+xorSize+andSize)

	binary.LittleEndian.PutUint32(bits[0:], headerSize)
	binary.LittleEndian.PutUint32(bits[4:], overlaySize)
	// A 32-bit icon is twice as tall as it is wide: the XOR bitmap first, the
	// AND mask under it.
	binary.LittleEndian.PutUint32(bits[8:], 2*overlaySize)
	binary.LittleEndian.PutUint16(bits[12:], 1)
	binary.LittleEndian.PutUint16(bits[14:], 32)
	binary.LittleEndian.PutUint32(bits[20:], xorSize+andSize)

	fill, glyph := overlayColours(overlay)
	for y := range overlaySize {
		// DIB rows run bottom to top.
		row := headerSize + (overlaySize-1-y)*overlaySize*4
		for x := range overlaySize {
			alpha, colour := overlayPixel(float64(x)+0.5, float64(y)+0.5, overlay, fill, glyph)
			pixel := row + x*4
			bits[pixel] = colour[2] // B
			bits[pixel+1] = colour[1]
			bits[pixel+2] = colour[0]
			bits[pixel+3] = alpha
		}
	}
	// The AND mask stays zero: with an alpha channel it is the alpha that makes
	// a pixel transparent, and an all-zero mask keeps every drawn pixel.
	return bits
}

// overlayColours is the filled circle and the colour of the glyph over it.
func overlayColours(overlay taskbarOutcome) (fill, glyph [3]byte) {
	glyph = [3]byte{0xff, 0xff, 0xff}
	if overlay == overlayFailure {
		return [3]byte{0xd1, 0x3a, 0x3a}, glyph
	}
	return [3]byte{0x2f, 0xa8, 0x4a}, glyph
}

// overlayPixel is one antialiased pixel of the badge: transparent outside the
// circle, the fill inside it, and the glyph where the stroke passes.
func overlayPixel(x, y float64, overlay taskbarOutcome, fill, glyph [3]byte) (alpha byte, colour [3]byte) {
	centre := float64(overlaySize) / 2
	distance := math.Hypot(x-centre, y-centre)
	inside := overlayRadius + 0.5 - distance
	if inside <= 0 {
		return overlayTranspr, fill
	}
	stroke := overlayStroke / 2
	glyphDistance := overlayGlyphDistance(x, y, overlay)
	if glyphDistance <= stroke+0.5 {
		if glyphDistance <= stroke-0.5 {
			return overlayOpaque, glyph
		}
		// Halfway through the glyph's edge: mix so the diagonal lines do not
		// look like stairs.
		mix := (stroke + 0.5 - glyphDistance) / 1
		return overlayOpaque, blend(fill, glyph, mix)
	}
	if inside < 1 {
		return byte(overlayOpaque * inside), fill
	}
	return overlayOpaque, fill
}

// overlayGlyphDistance is the distance from one point to the glyph the badge
// carries: a check or a cross, drawn as two strokes.
func overlayGlyphDistance(x, y float64, overlay taskbarOutcome) float64 {
	if overlay == overlayFailure {
		return math.Min(
			segmentDistance(x, y, 10.5, 10.5, 21.5, 21.5),
			segmentDistance(x, y, 21.5, 10.5, 10.5, 21.5),
		)
	}
	return math.Min(
		segmentDistance(x, y, 9, 16.5, 14, 21.5),
		segmentDistance(x, y, 14, 21.5, 23, 10.5),
	)
}

// segmentDistance is the distance from a point to a line segment, which is what
// gives the strokes of the glyph a constant width.
func segmentDistance(x, y, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	length2 := dx*dx + dy*dy
	if length2 == 0 {
		return math.Hypot(x-x1, y-y1)
	}
	t := ((x-x1)*dx + (y-y1)*dy) / length2
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(x-(x1+t*dx), y-(y1+t*dy))
}

func blend(from, to [3]byte, mix float64) [3]byte {
	mix = math.Max(0, math.Min(1, mix))
	var out [3]byte
	for index := range out {
		out[index] = byte(float64(from[index]) + (float64(to[index])-float64(from[index]))*mix)
	}
	return out
}
