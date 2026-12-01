package model

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDateTimeFormats(t *testing.T) {
	for _, value := range []string{
		"2020-10-01T12:34:56Z", "2020-10-01T12:34:56.123456Z",
		"2020-10-01T18:04:56+05:30", "2020-10-01T08:34:56-04:00",
		"2020-10-01 12:34:56", "2020-10-01",
	} {
		t.Run(value, func(t *testing.T) {
			var got DateTime
			raw, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			want := time.Date(2020, 10, 1, 12, 34, 56, 0, time.UTC)
			if value == "2020-10-01" {
				want = time.Date(2020, 10, 1, 0, 0, 0, 0, time.UTC)
			}
			if value == "2020-10-01T12:34:56.123456Z" {
				want = want.Add(123456 * time.Microsecond)
			}
			if !got.GetTime().Equal(want) {
				t.Fatalf("got %s, want %s", got.GetTime(), want)
			}
		})
	}
}

func TestDateTimeNullAndInvalidInput(t *testing.T) {
	initial := DateTime(time.Date(2020, 10, 1, 0, 0, 0, 0, time.UTC))
	for _, raw := range []string{`"not a date"`, `123`, `true`, `"2020-13-99"`} {
		got := initial
		if err := json.Unmarshal([]byte(raw), &got); err == nil {
			t.Fatalf("accepted %s", raw)
		}
		if got != initial {
			t.Fatal("invalid input changed previous value")
		}
	}
	got := initial
	if err := json.Unmarshal([]byte(" null "), &got); err != nil {
		t.Fatal(err)
	}
	if !got.GetTime().IsZero() {
		t.Fatal("null did not clear timestamp")
	}
}
