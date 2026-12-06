package native

import (
	"math"
	"testing"
	"time"

	"project/backend/api/model"
)

func TestAllMetrics(t *testing.T) {
	stat := &model.UserStats{
		Timestamp: time.Unix(1000, 0), PPRaw: 11.25, PPRank: 21, Accuracy: 98.75,
		Level: 103.25, PlayCount: 42, RankedScore: "123456789", TotalScore: "987654321",
		CountRankSS: 51, CountRankS: 61, CountRankA: 71, Count300: 301, Count100: 101, Count50: 52,
	}
	want := []float64{11.25, 21, 98.75, 103.25, 42, 123456789, 987654321, 51, 61, 71, 301, 101, 52}
	if len(metrics) != len(want) {
		t.Fatal("missing metric")
	}
	for i, metric := range metrics {
		got := points([]*model.UserStats{nil, {}, stat}, metric)
		if len(got) != 1 || got[0].value != want[i] || metric.inverse != (i == 1) {
			t.Errorf("%s: got %v, want %v", metric.label, got, want[i])
		}
	}
	if !math.IsNaN(score("")) || !math.IsNaN(score("invalid")) {
		t.Fatal("invalid score must not plot as zero")
	}
}

func TestNearestAndSparseZoom(t *testing.T) {
	data := series{points: []point{{100, 10}, {300, 30}}}
	other := []point{{180, 18}, {320, 32}}
	if nearest(data.points, 200).at != 100 || nearest(other, 200).at != 180 {
		t.Fatal("nearest points must be independent, with ties choosing the earlier observation")
	}
	if nearest(data.points, 1).at != 100 || nearest(data.points, 1000).at != 300 {
		t.Fatal("endpoints lost")
	}
	c := chart{view: interval{150, 250}}
	visible := c.visible(data)
	if len(visible) != 2 {
		t.Fatal("zoom into a gap lost its connecting segment")
	}
	a, b, ok := clipSegment(visible[0], visible[1], c.view)
	if !ok || a != (point{150, 15}) || b != (point{250, 25}) {
		t.Fatalf("wrong clipped segment %v %v", a, b)
	}
	domain := interval{0, float64(48 * time.Hour / time.Millisecond)}
	zoom := domain.zoom(domain, 0.25, 2)
	if zoom.size() >= domain.size() || zoom.at(0.25) != domain.at(0.25) {
		t.Fatal("zoom lost cursor anchor")
	}
	if zoom.zoom(domain, 0.25, -50) != domain {
		t.Fatal("zoom out exceeded domain")
	}
}

func TestSamplingKeepsSpikesAndBoundsDrawCount(t *testing.T) {
	data := make([]point, 10000)
	for i := range data {
		data[i] = point{int64(i), 10}
	}
	data[4321].value = 900
	var got []point
	sample(data, 120, func(p point) { got = append(got, p) })
	if len(got) > 120 || got[0] != data[0] || got[len(got)-1] != data[len(data)-1] {
		t.Fatal("sampling lost bounds or exceeded budget")
	}
	for _, p := range got {
		if p.value == 900 {
			return
		}
	}
	t.Fatal("sampling lost spike")
}
