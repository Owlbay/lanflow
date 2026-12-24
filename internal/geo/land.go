package geo

import (
	"encoding/base64"
	"encoding/binary"
)

// LatLon is a point of the ground, in degrees.
type LatLon struct{ Lat, Lon float64 }

// LandOutline decodes the coastlines of land_outline_data.go: closed rings,
// the last point joined to the first, straight between two points. A point is
// on land when an odd number of rings go around it: a lake is a ring within
// one. A continent across the 180th meridian is cut there into two rings that
// share the edge. It decodes anew at each call; keep what it returns.
func LandOutline() [][]LatLon {
	b, err := base64.StdEncoding.DecodeString(landOutline)
	if err != nil {
		return nil
	}
	deg := func(b []byte) float64 { return float64(int16(binary.LittleEndian.Uint16(b))) / 100 }
	var rings [][]LatLon
	for len(b) >= 2 {
		n := int(binary.LittleEndian.Uint16(b))
		b = b[2:]
		if len(b) < 4*n {
			return nil // generated data is corrupt: no land
		}
		ring := make([]LatLon, n)
		for i := range ring {
			ring[i] = LatLon{Lat: deg(b[4*i:]), Lon: deg(b[4*i+2:])}
		}
		rings, b = append(rings, ring), b[4*n:]
	}
	return rings
}
