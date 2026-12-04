package jsonr

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/koct9i/sand/cli/duration"
	"github.com/koct9i/sand/cli/size"
)

var (
	UnitsMarshalers = json.JoinMarshalers(
		size.SizeMarshalFunc[int](),
		size.SizeMarshalFunc[uint](),
		size.SizeMarshalFunc[int64](),
		size.SizeMarshalFunc[uint64](),
		duration.DurationMarshalFunc(),
	)

	UnitsUnmarshalers = json.JoinUnmarshalers(
		size.SizeUnmarshalFunc[int](),
		size.SizeUnmarshalFunc[uint](),
		size.SizeUnmarshalFunc[int64](),
		size.SizeUnmarshalFunc[uint64](),
		duration.DurationUnmarshalFunc(),
	)

	DefaultOptions = json.JoinOptions(
		json.WithMarshalers(UnitsMarshalers),
		json.WithUnmarshalers(UnitsUnmarshalers),
		json.RejectUnknownMembers(true),
		jsontext.WithIndent("  "),
	)
)
