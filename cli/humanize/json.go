package humanize

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

var (
	UnitsMarshalers = json.JoinMarshalers(
		SizeMarshalFunc[int](),
		SizeMarshalFunc[uint](),
		SizeMarshalFunc[int64](),
		SizeMarshalFunc[uint64](),
		DurationMarshalFunc(),
	)

	UnitsUnmarshalers = json.JoinUnmarshalers(
		SizeUnmarshalFunc[int](),
		SizeUnmarshalFunc[uint](),
		SizeUnmarshalFunc[int64](),
		SizeUnmarshalFunc[uint64](),
		DurationUnmarshalFunc(),
	)

	JSONOptions = json.JoinOptions(
		json.WithMarshalers(UnitsMarshalers),
		json.WithUnmarshalers(UnitsUnmarshalers),
		json.Deterministic(true),
		json.RejectUnknownMembers(true),
		jsontext.WithIndent("  "),
	)
)
