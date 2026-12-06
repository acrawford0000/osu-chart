package native

import (
	"cmp"
	"math"
	"slices"
	"sort"
	"strconv"
	"time"

	"project/backend/api/model"
)

type metric struct {
	label, group string
	decimals     int
	suffix       string
	inverse      bool
	value        func(*model.UserStats) float64
}

func score(raw string) float64 {
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || value < 0 {
		return math.NaN()
	}
	return value
}

var metrics = [...]metric{
	{"Performance (pp)", "Performance", 2, "", false, func(s *model.UserStats) float64 { return s.PPRaw }},
	{"Global rank", "Performance", 0, "", true, func(s *model.UserStats) float64 { return float64(s.PPRank) }},
	{"Accuracy", "Performance", 2, "%", false, func(s *model.UserStats) float64 { return s.Accuracy }},
	{"Level", "Performance", 2, "", false, func(s *model.UserStats) float64 { return s.Level }},
	{"Play count", "Activity", 0, "", false, func(s *model.UserStats) float64 { return float64(s.PlayCount) }},
	{"Ranked score", "Activity", 0, "", false, func(s *model.UserStats) float64 { return score(s.RankedScore) }},
	{"Total score", "Activity", 0, "", false, func(s *model.UserStats) float64 { return score(s.TotalScore) }},
	{"SS ranks", "Grades", 0, "", false, func(s *model.UserStats) float64 { return float64(s.CountRankSS) }},
	{"S ranks", "Grades", 0, "", false, func(s *model.UserStats) float64 { return float64(s.CountRankS) }},
	{"A ranks", "Grades", 0, "", false, func(s *model.UserStats) float64 { return float64(s.CountRankA) }},
	{"300 hits", "Hit results", 0, "", false, func(s *model.UserStats) float64 { return float64(s.Count300) }},
	{"100 hits", "Hit results", 0, "", false, func(s *model.UserStats) float64 { return float64(s.Count100) }},
	{"50 hits", "Hit results", 0, "", false, func(s *model.UserStats) float64 { return float64(s.Count50) }},
}

type point struct {
	at    int64
	value float64
}

type series struct {
	key, name string
	points    []point
}

func points(history []*model.UserStats, metric metric) []point {
	result := make([]point, 0, len(history))
	for _, snapshot := range history {
		if snapshot == nil || snapshot.Timestamp.IsZero() {
			continue
		}
		value := metric.value(snapshot)
		if !math.IsNaN(value) && !math.IsInf(value, 0) {
			result = append(result, point{snapshot.Timestamp.UnixMilli(), value})
		}
	}
	slices.SortStableFunc(result, func(a, b point) int { return cmp.Compare(a.at, b.at) })
	return result
}

func nearest(points []point, at int64) point {
	i := sort.Search(len(points), func(i int) bool { return points[i].at >= at })
	if i == len(points) || i > 0 && at-points[i-1].at <= points[i].at-at {
		return points[i-1]
	}
	return points[i]
}

type interval struct{ start, end float64 }

func (r interval) size() float64               { return r.end - r.start }
func (r interval) at(fraction float64) float64 { return r.start + fraction*r.size() }

func (r interval) clamp(domain interval) interval {
	width := min(r.size(), domain.size())
	start := min(max(r.start, domain.start), domain.end-width)
	return interval{start, start + width}
}

func (r interval) zoom(domain interval, cursor, steps float64) interval {
	width := min(domain.size(), max(float64(time.Hour/time.Millisecond), r.size()*math.Pow(0.8, steps)))
	start := r.at(cursor) - cursor*width
	return (interval{start, start + width}).clamp(domain)
}

type chart struct {
	series       []series
	revision     uint64
	metric       int
	domain, view interval
	hidden       map[string]bool
}

func (c *chart) sync(state *State, selected int) {
	if c.revision == state.Revision && c.metric == selected {
		return
	}
	c.revision, c.metric = state.Revision, selected
	c.series = nil
	first, last := math.Inf(1), math.Inf(-1)
	for _, player := range state.Players {
		data := points(player.History, metrics[selected])
		if len(data) > 0 {
			first = min(first, float64(data[0].at))
			last = max(last, float64(data[len(data)-1].at))
		}
		c.series = append(c.series, series{player.Key, player.Name, data})
	}
	if math.IsInf(first, 1) {
		c.domain, c.view = interval{}, interval{}
		return
	}
	if first == last {
		first -= float64(12 * time.Hour / time.Millisecond)
		last += float64(12 * time.Hour / time.Millisecond)
	}
	domain := interval{first, last}
	if c.view == c.domain || c.view.size() <= 0 || c.view.end <= first || c.view.start >= last {
		c.view = domain
	} else {
		c.view = c.view.clamp(domain)
	}
	c.domain = domain
}

func (c *chart) visible(data series) []point {
	start := sort.Search(len(data.points), func(i int) bool { return float64(data.points[i].at) >= c.view.start })
	end := sort.Search(len(data.points), func(i int) bool { return float64(data.points[i].at) > c.view.end })
	if start == len(data.points) || end == 0 {
		return nil
	}
	return data.points[max(0, start-1):min(len(data.points), end+1)]
}

func clipSegment(a, b point, view interval) (point, point, bool) {
	if float64(b.at) < view.start || float64(a.at) > view.end {
		return a, b, false
	}
	if a.at == b.at {
		return a, b, true
	}
	valueAt := func(t float64) float64 {
		return a.value + (b.value-a.value)*(t-float64(a.at))/float64(b.at-a.at)
	}
	return point{int64(max(float64(a.at), view.start)), valueAt(max(float64(a.at), view.start))},
		point{int64(min(float64(b.at), view.end)), valueAt(min(float64(b.at), view.end))}, true
}

// sample selects a bounded number of drawing points while retaining full data for hover.
func sample(points []point, budget int, visit func(point)) {
	if len(points) <= budget {
		for _, point := range points {
			visit(point)
		}
		return
	}
	visit(points[0])
	buckets := (budget - 2) / 2
	for bucket := range buckets {
		start := 1 + bucket*(len(points)-2)/buckets
		end := 1 + (bucket+1)*(len(points)-2)/buckets
		low, high := start, start
		for i := start + 1; i < end; i++ {
			if points[i].value < points[low].value {
				low = i
			}
			if points[i].value > points[high].value {
				high = i
			}
		}
		visit(points[min(low, high)])
		if low != high {
			visit(points[max(low, high)])
		}
	}
	visit(points[len(points)-1])
}
