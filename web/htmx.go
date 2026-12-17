package web

import "net/http"

// IsHTMXRequest reports whether htmx issued the request, which sends
// "HX-Request: true" on every request it makes. Handlers that answer with a
// fragment for htmx and a full page otherwise must also set
// "Vary: HX-Request" on those responses so caches keep them apart.
func IsHTMXRequest(request *http.Request) bool {
	return request.Header.Get("HX-Request") == "true"
}
