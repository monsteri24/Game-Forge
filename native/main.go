//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"runtime"
	"sort"
	"syscall"
	"unsafe"
)

var u = syscall.NewLazyDLL("user32.dll")
var g = syscall.NewLazyDLL("gdi32.dll")
var k = syscall.NewLazyDLL("kernel32.dll")
var dlg = syscall.NewLazyDLL("comdlg32.dll")

func call(d *syscall.LazyDLL, n string, a ...uintptr) uintptr {
	r, _, _ := d.NewProc(n).Call(a...)
	return r
}
func ptr[T any](p *T) uintptr { return uintptr(unsafe.Pointer(p)) }
func wide(s string) *uint16   { p, _ := syscall.UTF16PtrFromString(s); return p }
func w(s string) uintptr      { return ptr(wide(s)) }
func num(n int) uintptr       { return uintptr(n) }
func rgb(r, g, b int) uintptr { return uintptr(r | g<<8 | b<<16) }

var bg = rgb(20, 23, 29)
var panel = rgb(32, 36, 44)
var ink = rgb(222, 227, 234)
var muted = rgb(151, 163, 181)
var accent = rgb(255, 154, 92)

type rect struct{ L, T, R, B int32 }
type pt struct{ X, Y int32 }
type msg struct {
	H       uintptr
	M       uint32
	W, L    uintptr
	Time    uint32
	P       pt
	Private uint32
}
type paint struct {
	DC              uintptr
	Erase           int32
	R               rect
	Restore, Update int32
	Reserved        [32]byte
}
type wc struct {
	Style                                      uint32
	Proc                                       uintptr
	ClsExtra, WndExtra                         int32
	Instance, Icon, Cursor, Brush, Menu, Class uintptr
}
type V [3]float64
type Key struct {
	T               float64
	Pos, Rot, Scale V
}
type Obj struct {
	Name, Kind      string
	Pos, Rot, Scale V
	Color           uint32
	Anchor          bool
	Script          string
	Keys            []Key
}
type Project struct{ Objects []Obj }

var scene []Obj
var selected = -1
var undo, redo [][]byte
var mode = "Select"
var status = "Ready"
var hwnd, editor uintptr
var brush uintptr
var width, height = 1180, 760
var yaw, pitch, zoom = .65, .38, 8.
var panX, panY float64
var timeline float64
var playing, preview, drag, transform, panning, updating bool
var lastX, lastY int
var filePath string

func current() *Obj {
	if selected >= 0 && selected < len(scene) {
		return &scene[selected]
	}
	return nil
}
func snap() []byte { b, _ := json.Marshal(Project{scene}); return b }
func remember() {
	undo = append(undo, snap())
	if len(undo) > 80 {
		undo = undo[1:]
	}
	redo = nil
}
func restore(b []byte) {
	var p Project
	if json.Unmarshal(b, &p) == nil {
		scene = p.Objects
		if selected >= len(scene) {
			selected = len(scene) - 1
		}
		syncEditor()
		refresh()
	}
}
func back() {
	if len(undo) > 0 {
		redo = append(redo, snap())
		b := undo[len(undo)-1]
		undo = undo[:len(undo)-1]
		restore(b)
	}
}
func forward() {
	if len(redo) > 0 {
		undo = append(undo, snap())
		b := redo[len(redo)-1]
		redo = redo[:len(redo)-1]
		restore(b)
	}
}
func add(kind string) {
	remember()
	y := 1.
	if kind == "Plane" {
		y = 0
	}
	scene = append(scene, Obj{Name: fmt.Sprintf("%s %d", kind, len(scene)+1), Kind: kind, Pos: V{0, y, 0}, Scale: V{1, 1, 1}, Color: uint32(rgb(107, 135, 182)), Anchor: true})
	selected = len(scene) - 1
	preview = false
	syncEditor()
	refresh()
}
func duplicate() {
	if o := current(); o != nil {
		remember()
		b, _ := json.Marshal(o)
		var n Obj
		json.Unmarshal(b, &n)
		n.Name += " copy"
		n.Pos[0]++
		scene = append(scene, n)
		selected = len(scene) - 1
		syncEditor()
		refresh()
	}
}
func remove() {
	if current() != nil {
		remember()
		scene = append(scene[:selected], scene[selected+1:]...)
		if selected >= len(scene) {
			selected = len(scene) - 1
		}
		syncEditor()
		refresh()
	}
}
func refresh() {
	if hwnd != 0 {
		call(u, "InvalidateRect", hwnd, 0, 0)
	}
}
func syncEditor() {
	if editor == 0 {
		return
	}
	updating = true
	s := ""
	if o := current(); o != nil {
		s = o.Script
	}
	call(u, "SetWindowTextW", editor, w(s))
	updating = false
}
func readEditor() {
	if updating {
		return
	}
	if o := current(); o != nil {
		n := int(call(u, "GetWindowTextLengthW", editor))
		b := make([]uint16, n+1)
		call(u, "GetWindowTextW", editor, ptr(&b[0]), uintptr(n+1))
		o.Script = syscall.UTF16ToString(b)
	}
}
func fill(dc uintptr, x, y, x2, y2 int, c uintptr) {
	r := rect{int32(x), int32(y), int32(x2), int32(y2)}
	b := call(g, "CreateSolidBrush", c)
	call(u, "FillRect", dc, ptr(&r), b)
	call(g, "DeleteObject", b)
}
func text(dc uintptr, x, y int, s string, c uintptr) {
	b := syscall.StringToUTF16(s)
	call(g, "SetTextColor", dc, c)
	call(g, "TextOutW", dc, num(x), num(y), ptr(&b[0]), uintptr(len(b)-1))
}
func line(dc uintptr, x, y, x2, y2 int, c uintptr) {
	p := call(g, "CreatePen", 0, 1, c)
	old := call(g, "SelectObject", dc, p)
	call(g, "MoveToEx", dc, num(x), num(y), 0)
	call(g, "LineTo", dc, num(x2), num(y2))
	call(g, "SelectObject", dc, old)
	call(g, "DeleteObject", p)
}

type Button struct {
	X, Y, W, H int
	Label      string
	F          func()
}

var buttons []Button

func button(dc uintptr, x, y, ww int, s string, f func(), active bool) {
	c := rgb(47, 54, 67)
	if active {
		c = rgb(92, 70, 53)
	}
	fill(dc, x, y, x+ww, y+25, c)
	text(dc, x+6, y+5, s, ink)
	buttons = append(buttons, Button{x, y, ww, 25, s, f})
}
func title(dc uintptr, x, y int, s string) { text(dc, x, y, s, muted) }
func bounds() (int, int, int, int)         { return 180, 85, width - 265, height - 135 }

type P struct {
	x, y, d float64
	ok      bool
}
type Face struct {
	p   []P
	d   float64
	i   int
	col uintptr
}

var faces []Face

func project(v V) P {
	l, t, r, b := bounds()
	a := v[0]*math.Cos(yaw) - v[2]*math.Sin(yaw)
	z := v[0]*math.Sin(yaw) + v[2]*math.Cos(yaw)
	d := v[1]*math.Sin(pitch) + z*math.Cos(pitch) + zoom
	h := v[1]*math.Cos(pitch) - z*math.Sin(pitch)
	if d < .2 {
		return P{}
	}
	f := math.Min(float64(r-l), float64(b-t)) * .85 / d
	return P{float64(l+r)/2 + panX + a*f, float64(t+b)/2 + panY - h*f, d, true}
}
func rotate(v V, r V) V {
	x, y, z := v[0], v[1], v[2]
	a, b, c := r[0]*math.Pi/180, r[1]*math.Pi/180, r[2]*math.Pi/180
	y, z = y*math.Cos(a)-z*math.Sin(a), y*math.Sin(a)+z*math.Cos(a)
	x, z = x*math.Cos(b)+z*math.Sin(b), -x*math.Sin(b)+z*math.Cos(b)
	x, y = x*math.Cos(c)-y*math.Sin(c), x*math.Sin(c)+y*math.Cos(c)
	return V{x, y, z}
}
func mesh(kind string) ([]V, [][]int) {
	if kind == "Plane" {
		return []V{{-1, 0, -1}, {1, 0, -1}, {1, 0, 1}, {-1, 0, 1}}, [][]int{{0, 1, 2, 3}}
	}
	if kind == "Sphere" {
		var v []V
		var f [][]int
		for i := 0; i <= 10; i++ {
			a := math.Pi * float64(i) / 10
			for j := 0; j < 16; j++ {
				b := 2 * math.Pi * float64(j) / 16
				v = append(v, V{math.Sin(a) * math.Cos(b), math.Cos(a), math.Sin(a) * math.Sin(b)})
			}
		}
		for i := 0; i < 10; i++ {
			for j := 0; j < 16; j++ {
				f = append(f, []int{i*16 + j, i*16 + (j+1)%16, (i+1)*16 + (j+1)%16, (i+1)*16 + j})
			}
		}
		return v, f
	}
	return []V{{-1, -1, -1}, {1, -1, -1}, {1, 1, -1}, {-1, 1, -1}, {-1, -1, 1}, {1, -1, 1}, {1, 1, 1}, {-1, 1, 1}}, [][]int{{0, 1, 2, 3}, {4, 7, 6, 5}, {0, 4, 5, 1}, {3, 2, 6, 7}, {0, 3, 7, 4}, {1, 5, 6, 2}}
}
func pose(o Obj) Obj {
	if !preview || len(o.Keys) == 0 {
		return o
	}
	a, b := o.Keys[0], o.Keys[len(o.Keys)-1]
	for _, q := range o.Keys {
		if q.T <= timeline {
			a = q
		}
		if q.T >= timeline {
			b = q
			break
		}
	}
	f := 0.
	if b.T > a.T {
		f = math.Max(0, math.Min(1, (timeline-a.T)/(b.T-a.T)))
	}
	for i := 0; i < 3; i++ {
		o.Pos[i] = a.Pos[i] + f*(b.Pos[i]-a.Pos[i])
		o.Rot[i] = a.Rot[i] + f*(b.Rot[i]-a.Rot[i])
		o.Scale[i] = a.Scale[i] + f*(b.Scale[i]-a.Scale[i])
	}
	return o
}
func viewport(dc uintptr) {
	l, t, r, b := bounds()
	s := call(g, "SaveDC", dc)
	call(g, "IntersectClipRect", dc, num(l), num(t), num(r), num(b))
	for i := -12; i <= 12; i++ {
		n := float64(i)
		a, c := project(V{n, 0, -12}), project(V{n, 0, 12})
		if a.ok && c.ok {
			line(dc, int(a.x), int(a.y), int(c.x), int(c.y), rgb(47, 54, 65))
		}
		a, c = project(V{-12, 0, n}), project(V{12, 0, n})
		if a.ok && c.ok {
			line(dc, int(a.x), int(a.y), int(c.x), int(c.y), rgb(47, 54, 65))
		}
	}
	faces = nil
	for i, original := range scene {
		o := pose(original)
		v, fs := mesh(o.Kind)
		ps := make([]P, len(v))
		for j, p := range v {
			for a := 0; a < 3; a++ {
				p[a] *= o.Scale[a]
			}
			p = rotate(p, o.Rot)
			for a := 0; a < 3; a++ {
				p[a] += o.Pos[a]
			}
			ps[j] = project(p)
		}
		for j, f := range fs {
			face := Face{i: i}
			valid := true
			for _, a := range f {
				if !ps[a].ok {
					valid = false
					break
				}
				face.p = append(face.p, ps[a])
				face.d += ps[a].d
			}
			if valid {
				face.d /= float64(len(f))
				shade := .65 + float64(j%5)*.07
				face.col = rgb(int(float64(o.Color&255)*shade), int(float64((o.Color>>8)&255)*shade), int(float64((o.Color>>16)&255)*shade))
				faces = append(faces, face)
			}
		}
	}
	sort.SliceStable(faces, func(i, j int) bool { return faces[i].d > faces[j].d })
	for _, f := range faces {
		p := make([]pt, len(f.p))
		for i, q := range f.p {
			p[i] = pt{int32(q.x), int32(q.y)}
		}
		br := call(g, "CreateSolidBrush", f.col)
		c := rgb(37, 43, 53)
		if f.i == selected {
			c = accent
		}
		pen := call(g, "CreatePen", 0, 1, c)
		ob := call(g, "SelectObject", dc, br)
		op := call(g, "SelectObject", dc, pen)
		call(g, "Polygon", dc, ptr(&p[0]), uintptr(len(p)))
		call(g, "SelectObject", dc, ob)
		call(g, "SelectObject", dc, op)
		call(g, "DeleteObject", br)
		call(g, "DeleteObject", pen)
	}
	text(dc, l+12, t+8, "PERSPECTIVE", muted)
	call(g, "RestoreDC", dc, s)
}
func hit(x, y float64, f Face) bool {
	inside := false
	j := len(f.p) - 1
	for i, a := range f.p {
		b := f.p[j]
		if (a.y > y) != (b.y > y) && x < (b.x-a.x)*(y-a.y)/(b.y-a.y)+a.x {
			inside = !inside
		}
		j = i
	}
	return inside
}
func keyAdd() {
	if o := current(); o != nil {
		remember()
		for i, q := range o.Keys {
			if math.Abs(q.T-timeline) < .03 {
				o.Keys = append(o.Keys[:i], o.Keys[i+1:]...)
				break
			}
		}
		o.Keys = append(o.Keys, Key{timeline, o.Pos, o.Rot, o.Scale})
		sort.Slice(o.Keys, func(i, j int) bool { return o.Keys[i].T < o.Keys[j].T })
		refresh()
	}
}
func change(axis, component int, delta float64) {
	if o := current(); o != nil {
		remember()
		preview = false
		switch axis {
		case 0:
			o.Pos[component] += delta
		case 1:
			o.Rot[component] += delta
		case 2:
			o.Scale[component] = math.Max(.05, o.Scale[component]+delta)
		}
		refresh()
	}
}
func save() {
	path := choose(true)
	if path == "" {
		return
	}
	if err := os.WriteFile(path, snap(), 0600); err != nil {
		status = err.Error()
	} else {
		filePath = path
		status = "Saved: " + path
	}
	refresh()
}
func open() {
	path := choose(false)
	if path == "" {
		return
	}
	b, err := os.ReadFile(path)
	var p Project
	if err != nil || json.Unmarshal(b, &p) != nil {
		status = "Invalid project"
		refresh()
		return
	}
	for _, o := range p.Objects {
		if o.Kind != "Cube" && o.Kind != "Sphere" && o.Kind != "Plane" {
			status = "Invalid object"
			refresh()
			return
		}
	}
	remember()
	scene = p.Objects
	selected = -1
	if len(scene) > 0 {
		selected = 0
	}
	filePath = path
	preview = false
	timeline = 0
	syncEditor()
	status = "Opened: " + path
	refresh()
}

type ofn struct {
	Size                                   uint32
	Owner, Instance, Filter, CustomFilter  uintptr
	MaxCust, FilterIndex                   uint32
	File                                   uintptr
	MaxFile                                uint32
	FileTitle                              uintptr
	MaxTitle                               uint32
	InitialDir, Title                      uintptr
	Flags                                  uint32
	FileOffset, FileExt                    uint16
	DefExt, Data, Hook, Template, Reserved uintptr
	Reserved2, FlagsEx                     uint32
}

func choose(save bool) string {
	b := make([]uint16, 1024)
	if filePath != "" {
		copy(b, syscall.StringToUTF16(filePath))
	}
	filter := []uint16{'F', 'o', 'r', 'g', 'e', ' ', 's', 'c', 'e', 'n', 'e', 0, '*', '.', 'j', 's', 'o', 'n', 0, 0}
	o := ofn{Owner: hwnd, Filter: ptr(&filter[0]), File: ptr(&b[0]), MaxFile: uint32(len(b)), Flags: 0x80000 | 0x800 | 0x8, DefExt: w("json")}
	o.Size = uint32(unsafe.Sizeof(o))
	n := "GetOpenFileNameW"
	if save {
		n = "GetSaveFileNameW"
		o.Flags |= 2
	} else {
		o.Flags |= 0x1000
	}
	if call(dlg, n, ptr(&o)) == 0 {
		return ""
	}
	return syscall.UTF16ToString(b)
}
func paintUI(dc uintptr) {
	buttons = nil
	call(g, "SetBkMode", dc, 1)
	call(g, "SelectObject", dc, call(g, "GetStockObject", 17))
	fill(dc, 0, 0, width, height, bg)
	fill(dc, 0, 0, width, 45, panel)
	text(dc, 14, 13, "FORGE  /  0.1.1", accent)
	button(dc, 165, 10, 55, "New", func() {
		if call(u, "MessageBoxW", hwnd, w("Clear current scene? Save first if needed."), w("Forge"), 4) == 6 {
			remember()
			scene = nil
			selected = -1
			syncEditor()
			refresh()
		}
	}, false)
	button(dc, 227, 10, 55, "Open", open, false)
	button(dc, 289, 10, 55, "Save", save, false)
	button(dc, 351, 10, 55, "Undo", back, false)
	button(dc, 413, 10, 55, "Redo", forward, false)
	fill(dc, 0, 45, 177, height-24, panel)
	title(dc, 12, 56, "EXPLORER")
	for i, o := range scene {
		if i >= math.MaxInt32 || 86+i*28 > height-160 {
			break
		}
		idx := i
		button(dc, 9, 83+i*28, 157, o.Name, func() { selected = idx; syncEditor(); refresh() }, i == selected)
	}
	y := height - 150
	for i, n := range []string{"Cube", "Sphere", "Plane"} {
		kind := n
		button(dc, 9, y+i*27, 77, n, func() { add(kind) }, false)
	}
	button(dc, 90, y, 77, "Duplicate", duplicate, false)
	button(dc, 90, y+27, 77, "Delete", remove, false)
	for i, n := range []string{"Select", "Move", "Rotate", "Scale"} {
		m := n
		button(dc, 185+i*68, 52, 63, n, func() { mode = m; refresh() }, mode == n)
	}
	viewport(dc)
	x := width - 260
	fill(dc, x, 45, width, height-24, panel)
	title(dc, x+12, 57, "INSPECTOR")
	if o := current(); o != nil {
		text(dc, x+12, 80, o.Name, ink)
		for a, n := range []string{"Position", "Rotation", "Scale"} {
			title(dc, x+12, 108+a*55, n)
			v := []V{o.Pos, o.Rot, o.Scale}[a]
			for c := 0; c < 3; c++ {
				ax, co := a, c
				step := .1
				if a == 1 {
					step = 5
				}
				xx := x + 12 + c*80
				text(dc, xx, 125+a*55, fmt.Sprintf("%c %.1f", "XYZ"[c], v[c]), ink)
				button(dc, xx, 142+a*55, 31, "-", func() { change(ax, co, -step) }, false)
				button(dc, xx+34, 142+a*55, 31, "+", func() { change(ax, co, step) }, false)
			}
		}
		button(dc, x+12, 282, 110, fmt.Sprintf("Anchor: %t", o.Anchor), func() { remember(); o.Anchor = !o.Anchor; refresh() }, o.Anchor)
		button(dc, x+130, 282, 110, "Color", func() {
			remember()
			colors := []uint32{uint32(rgb(107, 135, 182)), uint32(rgb(225, 106, 82)), uint32(rgb(112, 188, 140)), uint32(rgb(200, 165, 91))}
			i := 0
			for j, c := range colors {
				if c == o.Color {
					i = (j + 1) % len(colors)
				}
			}
			o.Color = colors[i]
			refresh()
		}, false)
	}
	title(dc, x+12, 317, "SCRIPT SOURCE (not executed)")
	l, _, r, b := bounds()
	fill(dc, l, b, r, height-24, panel)
	title(dc, l+8, b+8, "ANIMATOR")
	button(dc, l+95, b+4, 62, map[bool]string{true: "Pause", false: "Play"}[playing], func() {
		playing = !playing
		if playing && timeline >= 10 {
			timeline = 0
		}
		preview = true
		refresh()
	}, playing)
	button(dc, l+163, b+4, 75, "Add key", keyAdd, false)
	text(dc, l+245, b+9, fmt.Sprintf("%.2f s", timeline), ink)
	tx := l + 15
	tw := r - l - 30
	if tw > 0 {
		fill(dc, tx, b+44, tx+tw, b+72, rgb(51, 58, 70))
		for i := 0; i <= 10; i++ {
			xx := tx + i*tw/10
			line(dc, xx, b+44, xx, b+72, muted)
		}
		if o := current(); o != nil {
			for _, q := range o.Keys {
				xx := tx + int(q.T/10*float64(tw))
				fill(dc, xx-3, b+50, xx+4, b+66, accent)
			}
		}
		xx := tx + int(timeline/10*float64(tw))
		line(dc, xx, b+40, xx, b+78, ink)
	}
	fill(dc, 0, height-24, width, height, panel)
	text(dc, 10, height-20, status, muted)
}
func resize() {
	var r rect
	call(u, "GetClientRect", hwnd, ptr(&r))
	width, height = int(r.R), int(r.B)
	if editor != 0 {
		call(u, "MoveWindow", editor, num(width-248), 344, 236, num(int(math.Max(40, float64(height-378)))), 1)
	}
	refresh()
}
func proc(h uintptr, m uint32, wp, lp uintptr) uintptr {
	switch m {
	case 0x0005:
		if hwnd != 0 {
			resize()
		}
		return 0
	case 0x0014:
		return 1
	case 0x000f:
		var p paint
		dc := call(u, "BeginPaint", h, ptr(&p))
		mem := call(g, "CreateCompatibleDC", dc)
		bmp := call(g, "CreateCompatibleBitmap", dc, num(width), num(height))
		old := call(g, "SelectObject", mem, bmp)
		paintUI(mem)
		call(g, "BitBlt", dc, 0, 0, num(width), num(height), mem, 0, 0, 0xCC0020)
		call(g, "SelectObject", mem, old)
		call(g, "DeleteObject", bmp)
		call(g, "DeleteDC", mem)
		call(u, "EndPaint", h, ptr(&p))
		return 0
	case 0x0201:
		x, y := int(int16(lp)), int(int16(lp>>16))
		call(u, "SetFocus", h)
		for _, b := range buttons {
			if x >= b.X && x < b.X+b.W && y >= b.Y && y < b.Y+b.H {
				b.F()
				return 0
			}
		}
		l, t, r, b := bounds()
		if x >= l && x < r && y >= b+40 && y <= b+78 {
			timeline = math.Max(0, math.Min(10, float64(x-l-15)/float64(r-l-30)*10))
			playing = false
			preview = true
			refresh()
			return 0
		}
		if x >= l && x < r && y >= t && y < b {
			found := -1
			for i := len(faces) - 1; i >= 0; i-- {
				if hit(float64(x), float64(y), faces[i]) {
					found = faces[i].i
					break
				}
			}
			panning = wp&4 != 0
			if found >= 0 && !panning {
				selected = found
				syncEditor()
			}
			transform = found >= 0 && !panning && mode != "Select"
			if transform {
				remember()
				preview = false
			}
			drag = true
			lastX, lastY = x, y
			call(u, "SetCapture", h)
			refresh()
		}
		return 0
	case 0x0200:
		if drag {
			x, y := int(int16(lp)), int(int16(lp>>16))
			dx, dy := float64(x-lastX), float64(y-lastY)
			lastX, lastY = x, y
			if transform && current() != nil {
				o := current()
				switch mode {
				case "Move":
					o.Pos[0] += dx * .015
					o.Pos[1] -= dy * .015
				case "Rotate":
					o.Rot[1] += dx
					o.Rot[0] += dy
				case "Scale":
					for i := 0; i < 3; i++ {
						o.Scale[i] = math.Max(.05, math.Min(100, o.Scale[i]*math.Exp((dx-dy)*.008)))
					}
				}
			} else if panning {
				panX += dx
				panY += dy
			} else {
				yaw += dx * .008
				pitch = math.Max(-1.45, math.Min(1.45, pitch+dy*.008))
			}
			refresh()
		}
		return 0
	case 0x0202:
		drag = false
		call(u, "ReleaseCapture")
		return 0
	case 0x020a:
		zoom = math.Max(2, math.Min(80, zoom*math.Exp(-float64(int16(wp>>16))*.001)))
		refresh()
		return 0
	case 0x0100:
		ctrl := call(u, "GetKeyState", 0x11)&0x8000 != 0
		if ctrl {
			switch wp {
			case 'S':
				save()
			case 'D':
				duplicate()
			case 'Z':
				back()
			case 'Y':
				forward()
			}
		} else {
			switch wp {
			case 'E':
				mode = "Move"
			case 'R':
				mode = "Rotate"
			case 'T':
				mode = "Scale"
			case 0x1b:
				mode = "Select"
			case 0x2e:
				remove()
			}
		}
		refresh()
		return 0
	case 0x0111:
		if wp>>16&0xffff == 0x300 && lp == editor {
			readEditor()
		}
		return 0
	case 0x0133:
		call(g, "SetTextColor", wp, ink)
		call(g, "SetBkColor", wp, bg)
		return brush
	case 0x0113:
		if playing {
			timeline += .033
			if timeline >= 10 {
				timeline = 10
				playing = false
			}
			refresh()
		}
		return 0
	case 0x0002:
		call(u, "PostQuitMessage", 0)
		return 0
	}
	return call(u, "DefWindowProcW", h, uintptr(m), wp, lp)
}
func main() {
	runtime.LockOSThread()
	inst := call(k, "GetModuleHandleW", 0)
	name := wide("ForgeNativeWindow")
	brush = call(g, "CreateSolidBrush", bg)
	c := wc{Proc: syscall.NewCallback(proc), Instance: inst, Cursor: call(u, "LoadCursorW", 0, 32512), Brush: brush, Class: ptr(name)}
	if call(u, "RegisterClassW", ptr(&c)) == 0 {
		return
	}
	hwnd = call(u, "CreateWindowExW", 0, ptr(name), w("Forge"), 0x00CF0000, 100, 100, 1180, 760, 0, 0, inst, 0)
	if hwnd == 0 {
		return
	}
	editor = call(u, "CreateWindowExW", 0x200, w("EDIT"), w(""), 0x50011044, 0, 0, 100, 100, hwnd, 1001, inst, 0)
	call(u, "SendMessageW", editor, 0x30, call(g, "GetStockObject", 17), 1)
	add("Cube")
	undo = nil
	resize()
	call(u, "SetTimer", hwnd, 1, 33, 0)
	call(u, "ShowWindow", hwnd, 1)
	call(u, "UpdateWindow", hwnd)
	var m msg
	for {
		r := int32(call(u, "GetMessageW", ptr(&m), 0, 0, 0))
		if r <= 0 {
			break
		}
		call(u, "TranslateMessage", ptr(&m))
		call(u, "DispatchMessageW", ptr(&m))
	}
	call(g, "DeleteObject", brush)
}
