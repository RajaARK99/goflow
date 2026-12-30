package goflow

import (
	stdjson "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
)

// jsonProfile is encoding/json with three changes. Exact member names and no
// duplicates keep two spellings of one name from reaching the same field, and
// nil slices and maps become [] and {} instead of null.
var jsonProfile = json.JoinOptions(
	stdjson.DefaultOptionsV1(),
	json.MatchCaseInsensitiveNames(false),
	jsontext.AllowDuplicateNames(false),
	jsontext.AllowInvalidUTF8(false),
	json.FormatNilSliceAsNull(false),
	json.FormatNilMapAsNull(false),
)

func encodeJSON(w io.Writer, v any) error { return json.MarshalWrite(w, v, jsonProfile) }

func decodeJSON(data []byte, dst any) error {
	err := json.Unmarshal(data, dst, jsonProfile)
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*stdjson.InvalidUnmarshalError](err); ok {
		return fmt.Errorf("decode body: %w", err) // a bug in the handler
	}
	if !jsontext.Value(data).IsValid() {
		return errMalformedJSON.WithCause(err)
	}
	return errValidation.WithCause(err)
}
