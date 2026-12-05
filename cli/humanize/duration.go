package humanize

import (
	"encoding/json/v2"
	"time"
)

// DurationMarshalFunc constructs an opt-in marshaler for time.Duration values.
// Pass it to json.WithMarshalers. Durations use their time.Duration.String form.
func DurationMarshalFunc() *json.Marshalers {
	return json.MarshalFunc(func(value time.Duration) ([]byte, error) {
		return json.Marshal(value.String())
	})
}

// DurationUnmarshalFunc constructs an opt-in unmarshaler for time.Duration values.
// Pass it to json.WithUnmarshalers. Strings use time.ParseDuration; null becomes
// zero. Invalid input leaves the destination unchanged.
func DurationUnmarshalFunc() *json.Unmarshalers {
	return json.UnmarshalFunc(func(data []byte, dst *time.Duration) error {
		if string(data) == "null" {
			*dst = 0
			return nil
		}
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		value, err := time.ParseDuration(text)
		if err != nil {
			return err
		}
		*dst = value
		return nil
	})
}
