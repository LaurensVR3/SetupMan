package telemetry

// The map projection of the 3D view (D-242): transverse Mercator on the GRS80 / WGS84 ellipsoid with its middle
// meridian through the track's origin. True to scale there, so a game's metres fit without being bent; over a
// rally stage of 12 km a round, flat Earth was up to 5 m wrong. Kruger's series, good to well under a millimetre.

import (
	"math"
	"sync"
)

const (
	ellA = 6378137.0
	ellF = 1 / 298.257222101
	ellN = ellF / (2 - ellF)
)

var (
	ellE  = math.Sqrt(ellF * (2 - ellF))
	ellR  = ellA / (1 + ellN) * (1 + ellN*ellN/4 + ellN*ellN*ellN*ellN/64)
	alpha = [4]float64{
		ellN/2 - 2*ellN*ellN/3 + 5*ellN*ellN*ellN/16 + 41*math.Pow(ellN, 4)/180,
		13*ellN*ellN/48 - 3*ellN*ellN*ellN/5 + 557*math.Pow(ellN, 4)/1440,
		61*ellN*ellN*ellN/240 - 103*math.Pow(ellN, 4)/140,
		49561 * math.Pow(ellN, 4) / 161280}
	beta = [4]float64{
		ellN/2 - 2*ellN*ellN/3 + 37*ellN*ellN*ellN/96 - math.Pow(ellN, 4)/360,
		ellN*ellN/48 + ellN*ellN*ellN/15 - 437*math.Pow(ellN, 4)/1440,
		17*ellN*ellN*ellN/480 - 37*math.Pow(ellN, 4)/840,
		4397 * math.Pow(ellN, 4) / 161280}
)

// tmForward: metres east of the meridian lon0 and north of the equator.
func tmForward(lat, lon, lon0 float64) (e, n float64) {
	s, l := math.Sin(lat*math.Pi/180), (lon-lon0)*math.Pi/180
	t := math.Sinh(math.Atanh(s) - ellE*math.Atanh(ellE*s))
	xi, eta := math.Atan2(t, math.Cos(l)), math.Asinh(math.Sin(l)/math.Hypot(t, math.Cos(l)))
	x, y := xi, eta
	for j, a := range alpha {
		k := float64(2 * (j + 1))
		x += a * math.Sin(k*xi) * math.Cosh(k*eta)
		y += a * math.Cos(k*xi) * math.Sinh(k*eta)
	}
	return ellR * y, ellR * x
}

func tmInverse(e, n, lon0 float64) (lat, lon float64) {
	x, y := n/ellR, e/ellR
	xi, eta := x, y
	for j, b := range beta {
		k := float64(2 * (j + 1))
		xi -= b * math.Sin(k*x) * math.Cosh(k*y)
		eta -= b * math.Cos(k*x) * math.Sinh(k*y)
	}
	t := math.Sin(xi) / math.Hypot(math.Sinh(eta), math.Cos(xi)) // of the conformal latitude
	tau := t
	e2 := ellE * ellE
	for i := 0; i < 6; i++ { // Newton, converges in two or three steps
		sg := math.Sinh(ellE * math.Atanh(ellE*tau/math.Sqrt(1+tau*tau)))
		ti := tau*math.Sqrt(1+sg*sg) - sg*math.Sqrt(1+tau*tau)
		tau += (t - ti) / math.Sqrt(1+ti*ti) * (1 + (1-e2)*tau*tau) / ((1 - e2) * math.Sqrt(1+tau*tau))
	}
	return math.Atan(tau) * 180 / math.Pi, lon0 + math.Atan2(math.Sinh(eta), math.Cos(xi))*180/math.Pi
}

// LatLon turns E, N back into latitude and longitude.
func (g GeoTrack) LatLon(e, n float64) (lat, lon float64) {
	_, n0 := tmForward(g.Lat, g.Lon, g.Lon)
	return tmInverse(e, n+n0, g.Lon)
}

// EN turns latitude and longitude into metres east and north of the origin.
func (g GeoTrack) EN(lat, lon float64) (e, n float64) {
	_, n0 := tmForward(g.Lat, g.Lon, g.Lon)
	e, n = tmForward(lat, lon, g.Lon)
	return e, n - n0
}

// FromFlat converts lines that were stored on a round, flat Earth (before D-242; the generated circuits still are).
func (g GeoTrack) FromFlat() GeoTrack {
	out := GeoTrack{Lat: g.Lat, Lon: g.Lon, Ways: make([][]float32, len(g.Ways))}
	for i, w := range g.Ways {
		o := make([]float32, 0, len(w))
		for k := 0; k+1 < len(w); k += 2 {
			lat := g.Lat + float64(w[k+1])/earthR*180/math.Pi
			lon := g.Lon + float64(w[k])/(earthR*math.Cos(g.Lat*math.Pi/180))*180/math.Pi
			e, n := g.EN(lat, lon)
			o = append(o, float32(math.Round(e*100)/100), float32(math.Round(n*100)/100))
		}
		out.Ways[i] = o
	}
	return out
}

var flatDone sync.Map // track → converted GeoTrack

// Geo returns the shipped data of a track (ok false when SetupMan has none).
func Geo(track string) (GeoTrack, bool) {
	if g, ok := flatDone.Load(track); ok {
		return g.(GeoTrack), true
	}
	g, ok := geoTracks[track]
	if ok {
		g = g.FromFlat()
		flatDone.Store(track, g)
	}
	return g, ok
}
