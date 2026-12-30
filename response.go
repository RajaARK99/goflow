package goflow

import "net/http"

// response records whether, and with which status, a response was started.
type response struct {
	http.ResponseWriter
	status int
}

// WriteHeader records the status and passes it on.
func (w *response) WriteHeader(status int) {
	if w.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

// Write starts the response if necessary.
func (w *response) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets [http.ResponseController] reach the original writer.
func (w *response) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// FlushError is found by [http.ResponseController]. A flush sends the header.
func (w *response) FlushError() error {
	err := http.NewResponseController(w.ResponseWriter).Flush()
	if err == nil && w.status == 0 {
		w.status = http.StatusOK
	}
	return err
}
