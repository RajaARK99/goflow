package goflow

import (
	stdjson "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"

	"github.com/RajaARK99/goflow/internal/jsonx"
)

func encodeJSON(w io.Writer, v any) error { return json.MarshalWrite(w, v, jsonx.Profile) }

func decodeJSON(data []byte, dst any) error {
	err := json.Unmarshal(data, dst, jsonx.Profile)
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
