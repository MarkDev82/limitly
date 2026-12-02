package tokens

import "time"

// HeatGrid sums an hourly series (key: hours since the Unix epoch, UTC) into a weekday x
// hour-of-day grid in the given location: grid[0] is Monday, grid[6] Sunday. Each UTC hour
// goes to the local hour its START falls in (zones with a 30/45-minute offset are therefore
// approximate by up to half an hour).
func HeatGrid(hours map[int64]float64, from, to time.Time, loc *time.Location) [7][24]float64 {
	var g [7][24]float64
	for h, v := range hours {
		t := time.Unix(h*3600, 0).In(loc)
		if t.Before(from) || !t.Before(to) {
			continue
		}
		wd := (int(t.Weekday()) + 6) % 7 // Monday = 0
		g[wd][t.Hour()] += v
	}
	return g
}

// Busiest returns the weekday (0 = Monday) and hour of the largest cell, and whether the grid
// has any data.
func Busiest(g [7][24]float64) (wd, hour int, ok bool) {
	best := 0.0
	for d := range g {
		for h, v := range g[d] {
			if v > best {
				best, wd, hour, ok = v, d, h, true
			}
		}
	}
	return
}
