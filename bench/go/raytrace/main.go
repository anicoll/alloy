package main

import (
	"fmt"
	"math"
)

type vec struct{ x, y, z float64 }

func (a vec) add(b vec) vec       { return vec{a.x + b.x, a.y + b.y, a.z + b.z} }
func (a vec) sub(b vec) vec       { return vec{a.x - b.x, a.y - b.y, a.z - b.z} }
func (a vec) scale(k float64) vec { return vec{a.x * k, a.y * k, a.z * k} }
func (a vec) dot(b vec) float64   { return a.x*b.x + a.y*b.y + a.z*b.z }
func (a vec) unit() vec           { return a.scale(1 / math.Sqrt(a.dot(a))) }

type ray struct{ from, dir vec }
type hit struct {
	t      float64
	normal vec
	shine  float64
	colour vec
}
type shape interface{ hit(r ray) (hit, bool) }

type sphere struct {
	centre vec
	radius float64
	colour vec
	shine  float64
}

func (s sphere) hit(r ray) (hit, bool) {
	oc := r.from.sub(s.centre)
	b := oc.dot(r.dir)
	d := b*b - oc.dot(oc) + s.radius*s.radius
	if d < 0 {
		return hit{}, false
	}
	root := math.Sqrt(d)
	t := -b - root
	if t < 0.0001 {
		t = -b + root
	}
	if t < 0.0001 {
		return hit{}, false
	}
	p := r.from.add(r.dir.scale(t))
	return hit{t, p.sub(s.centre).scale(1 / s.radius), s.shine, s.colour}, true
}

type floor struct{ height float64 }

func (f floor) hit(r ray) (hit, bool) {
	if r.dir.y > -0.0001 {
		return hit{}, false
	}
	t := (f.height - r.from.y) / r.dir.y
	if t < 0.0001 {
		return hit{}, false
	}
	p := r.from.add(r.dir.scale(t))
	k := 0.9
	if (int(math.Floor(p.x))+int(math.Floor(p.z)))&1 == 0 {
		k = 0.2
	}
	return hit{t, vec{0, 1, 0}, 0.1, vec{k, k, k}}, true
}

func nearest(scene []shape, r ray) (hit, bool) {
	best, found, limit := hit{}, false, 1e30
	for _, s := range scene {
		if h, ok := s.hit(r); ok && h.t < limit {
			best, found, limit = h, true, h.t
		}
	}
	return best, found
}

func trace(scene []shape, r ray, depth int) vec {
	light := vec{0.5, 0.8, -0.6}.unit()
	if h, ok := nearest(scene, r); ok {
		p := r.from.add(r.dir.scale(h.t))
		bright := 0.1
		if _, dark := nearest(scene, ray{p, light}); !dark {
			bright += max(0, h.normal.dot(light)) * 0.9
		}
		c := h.colour.scale(bright)
		if depth > 0 && h.shine > 0 {
			mirror := r.dir.sub(h.normal.scale(2 * r.dir.dot(h.normal)))
			c = c.scale(1 - h.shine).add(trace(scene, ray{p, mirror}, depth-1).scale(h.shine))
		}
		return c
	}
	return vec{0.4, 0.6, 0.9}.scale(0.5 + 0.5*r.dir.y)
}

func main() {
	scene := []shape{floor{-1}}
	for i := 0; i < 8; i++ {
		a := float64(i)
		scene = append(scene, sphere{vec{a*0.9 - 3, math.Sin(a) * 0.5, 3 + math.Cos(a)}, 0.5, vec{0.2 + a*0.1, 0.9 - a*0.1, 0.5}, 0.3})
	}
	w, h := 480, 320
	total := vec{}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dir := vec{(float64(x) - float64(w)/2) / float64(h), (float64(h)/2 - float64(y)) / float64(h), 1}.unit()
			total = total.add(trace(scene, ray{vec{0, 0, -1}, dir}, 4))
		}
	}
	fmt.Printf("%.1f %.1f %.1f\n", total.x/1000, total.y/1000, total.z/1000)
}
