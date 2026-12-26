package httputil

import (
	"net/http"
	"time"
)

// ClearStreamDeadlines removes the per-request read/write deadlines for long-lived streaming
// responses (Realtime SSE, live build logs, observability log streams) so the server-wide
// WriteTimeout (Upgrade 37) does not terminate them. Wrapping ResponseWriters expose Unwrap,
// which http.ResponseController follows.
func ClearStreamDeadlines(w http.ResponseWriter) {
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})
	_ = rc.SetReadDeadline(time.Time{})
}
