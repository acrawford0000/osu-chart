package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

// DateTime is used to parse various timestamps returned by the osu! API.
// The API returns dates in more than one format.
type DateTime time.Time

func (t *DateTime) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		*t = DateTime{}
		return nil
	}
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	for _, layout := range []string{time.RFC3339Nano, time.DateTime, time.DateOnly} {
		if parsed, err := time.Parse(layout, value); err == nil {
			*t = DateTime(parsed)
			return nil
		}
	}
	return fmt.Errorf("invalid API timestamp %q", value)
}

func (t *DateTime) GetTime() time.Time {
	return time.Time(*t)
}

func (t *DateTime) String() string {
	return t.GetTime().Format("2006-01-02 15:04:05.000000")
}
