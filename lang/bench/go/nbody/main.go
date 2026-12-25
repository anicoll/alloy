package main

import (
	"fmt"
	"math"
)

type Body struct {
	x    float64
	y    float64
	z    float64
	vx   float64
	vy   float64
	vz   float64
	mass float64
}

const solarMass = 4.0 * math.Pi * math.Pi
const days = 365.24

func body(x, y, z, vx, vy, vz, mass float64) Body {
	return Body{x, y, z, vx * days, vy * days, vz * days, mass * solarMass}
}

func advance(bodies []Body, dt float64) {
	n := len(bodies)
	for i := 0; i < n; i++ {
		b := bodies[i]
		for j := i + 1; j < n; j++ {
			dx := b.x - bodies[j].x
			dy := b.y - bodies[j].y
			dz := b.z - bodies[j].z
			d2 := dx*dx + dy*dy + dz*dz
			mag := dt / (d2 * math.Sqrt(d2))
			mj := bodies[j].mass
			b.vx -= dx * mj * mag
			b.vy -= dy * mj * mag
			b.vz -= dz * mj * mag
			bodies[j].vx += dx * b.mass * mag
			bodies[j].vy += dy * b.mass * mag
			bodies[j].vz += dz * b.mass * mag
		}
		b.x += dt * b.vx
		b.y += dt * b.vy
		b.z += dt * b.vz
		bodies[i] = b
	}
}

func energy(bodies []Body) float64 {
	e := 0.0
	for i := 0; i < len(bodies); i++ {
		b := bodies[i]
		e += 0.5 * b.mass * (b.vx*b.vx + b.vy*b.vy + b.vz*b.vz)
		for j := i + 1; j < len(bodies); j++ {
			dx := b.x - bodies[j].x
			dy := b.y - bodies[j].y
			dz := b.z - bodies[j].z
			e -= (b.mass * bodies[j].mass) / math.Sqrt(dx*dx+dy*dy+dz*dz)
		}
	}
	return e
}

func main() {
	bodies := []Body{
		body(0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 1.0),
		body(4.84143144246472090230, -1.16032004402742838820, -0.10362204447112311047,
			0.00166007664274403694, 0.00769901118419740425, -0.00006904600169720630, 0.00095479193824244),
		body(8.34336671824457987, 4.12479856412430479, -0.40352341711438151,
			-0.00276742510726862411, 0.00499852801234917238, 0.00002304172975737639, 0.00028588598066613),
		body(12.894369562139131, -15.111151401698631, -0.22330757889265573,
			0.00296460137564761618, 0.00237847173959480950, -0.00002965895685402375, 0.00004366244043351),
		body(15.379697114850917, -25.919314609987964, 0.17925877295037118,
			0.00268067772490389322, 0.00162824170038242295, -0.00009515922545197159, 0.00005151389020466),
	}
	px := 0.0
	py := 0.0
	pz := 0.0
	for _, b := range bodies {
		px += b.vx * b.mass
		py += b.vy * b.mass
		pz += b.vz * b.mass
	}
	bodies[0].vx = -px / solarMass
	bodies[0].vy = -py / solarMass
	bodies[0].vz = -pz / solarMass
	fmt.Printf("%.9f\n", energy(bodies))
	for i := 0; i < 5000000; i++ {
		advance(bodies, 0.01)
	}
	fmt.Printf("%.9f\n", energy(bodies))
}
