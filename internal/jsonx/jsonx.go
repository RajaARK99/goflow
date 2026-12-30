// Package jsonx holds the JSON settings shared by the framework and the
// schema library.
package jsonx

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
)

// Profile is encoding/json with three changes. Exact member names and no
// duplicates keep two spellings of one name from reaching the same field, and
// nil slices and maps become [] and {} instead of null.
var Profile = jsonv2.JoinOptions(
	json.DefaultOptionsV1(),
	jsonv2.MatchCaseInsensitiveNames(false),
	jsontext.AllowDuplicateNames(false),
	jsontext.AllowInvalidUTF8(false),
	jsonv2.FormatNilSliceAsNull(false),
	jsonv2.FormatNilMapAsNull(false),
)
