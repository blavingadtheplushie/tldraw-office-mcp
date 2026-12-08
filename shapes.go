// shapes.go — helpers to build valid tldraw shape records (v1.26.0 / tlschema 5.7.0-next).
// Formats verified against real records exported by the server itself.
package main

import (
	"crypto/rand"
	"encoding/hex"
)

// newID returns a tldraw-style id: "shape:xxxxxxxxxxxxxxxxxxxx".
func newID(prefix string) string {
	b := make([]byte, 10)
	rand.Read(b)
	return prefix + ":" + hex.EncodeToString(b)
}

// richText builds a tldraw richText doc from plain lines ("" = empty paragraph).
func richText(lines []string) map[string]any {
	paras := make([]any, 0, len(lines))
	for _, line := range lines {
		p := map[string]any{"type": "paragraph"}
		if line != "" {
			p["content"] = []any{map[string]any{"type": "text", "text": line}}
		}
		paras = append(paras, p)
	}
	return map[string]any{"type": "doc", "content": paras}
}

func emptyRichText() map[string]any {
	return map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph"}}}
}

// baseShape returns the common shape fields (matches createShapeValidator).
func baseShape(pageID, index string, x, y float64) map[string]any {
	return map[string]any{
		"parentId":  pageID,
		"index":     index,
		"x":         x,
		"y":         y,
		"rotation":  0,
		"isLocked":  false,
		"opacity":   1,
		"meta":      map[string]any{},
	}
}

// GeoShape builds a rectangle/ellipse/… geo shape with a rich-text label.
// Props match geoShapeProps (w/h nonZero, growY positive, scale nonZero).
func GeoShape(pageID, index string, x, y, w, h float64, geo, color, fill string, label []string) map[string]any {
	s := baseShape(pageID, index, x, y)
	s["id"] = newID("shape")
	s["typeName"] = "shape"
	s["type"] = "geo"
	s["props"] = map[string]any{
		"geo":           geo,
		"dash":          "solid",
		"url":           "",
		"w":             w,
		"h":             h,
		"growY":         0,
		"scale":         1,
		"flipX":         false,
		"flipY":         false,
		"labelColor":    "black",
		"color":         color,
		"fill":          fill,
		"size":          "m",
		"font":          "sans",
		"align":         "middle",
		"verticalAlign": "middle",
		"richText":      richText(label),
	}
	return s
}

// TextShape builds a standalone text shape (w nonZero, autoSize bool).
func TextShape(pageID, index string, x, y, w float64, text []string, size string) map[string]any {
	s := baseShape(pageID, index, x, y)
	s["id"] = newID("shape")
	s["typeName"] = "shape"
	s["type"] = "text"
	s["props"] = map[string]any{
		"color":     "black",
		"size":      size,
		"font":      "sans",
		"textAlign": "start",
		"w":         w,
		"richText":  richText(text),
		"scale":     1,
		"autoSize":  false,
	}
	return s
}

// NoteShape builds a sticky note (no w/h; align/verticalAlign; fontSizeAdjustment nullable; textLastEditedBy nullable).
func NoteShape(pageID, index string, x, y float64, color string, text []string) map[string]any {
	s := baseShape(pageID, index, x, y)
	s["id"] = newID("shape")
	s["typeName"] = "shape"
	s["type"] = "note"
	s["props"] = map[string]any{
		"color":             color,
		"labelColor":        "black",
		"size":              "m",
		"font":              "sans",
		"fontSizeAdjustment": nil,
		"align":             "middle",
		"verticalAlign":     "middle",
		"growY":             0,
		"url":               "",
		"richText":          richText(text),
		"scale":             1,
		"textLastEditedBy":  nil,
	}
	return s
}

// ArrowShape builds an arrow from (x,y) to (x+dx, y+dy) — v8 format:
// start/end {x,y,z}, kind "arc", bend, labelPosition, elbowMidPoint.
func ArrowShape(pageID, index string, x, y, dx, dy float64, color string, label []string) map[string]any {
	s := baseShape(pageID, index, x, y)
	s["id"] = newID("shape")
	s["typeName"] = "shape"
	s["type"] = "arrow"
	s["props"] = map[string]any{
		"kind":           "arc",
		"labelColor":     "black",
		"color":          color,
		"fill":           "none",
		"dash":           "solid",
		"size":           "m",
		"arrowheadStart": "none",
		"arrowheadEnd":   "arrow",
		"font":           "sans",
		"start":          map[string]any{"x": 0, "y": 0, "z": 0},
		"end":            map[string]any{"x": dx, "y": dy, "z": 0},
		"bend":           0,
		"richText":       richText(label),
		"labelPosition":  0.5,
		"scale":          1,
		"elbowMidPoint":  0,
	}
	return s
}

// indexFor returns a valid fractional index for the n-th shape.
// Order: 0-9 < A-Z < a-z; a key must not end with "0" and must not be "a0".
// "a1" < "a2" < … < "a9" < "aA" < … < "aZ" < "aa" < … < "az" < "b1" …
func indexFor(n int) string {
	// 61 usable digits per position (1-9, A-Z, a-z)
	const base = 61
	digits := "123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	if n < base {
		return "a" + string(digits[n])
	}
	// two-digit: first char advances every 61
	hi := (n / base) - 1
	lo := n % base
	return string(digits[hi]) + string(digits[lo])
}
