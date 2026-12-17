package web

import (
	"net/http/httptest"
	"testing"
)

func TestIsHTMXRequestRecognizesHTMXHeaderOnly(t *testing.T) {
	htmxRequest := httptest.NewRequest("GET", "/games", nil)
	htmxRequest.Header.Set("HX-Request", "true")
	if !IsHTMXRequest(htmxRequest) {
		t.Fatal("HX-Request: true was not recognized")
	}

	plainRequest := httptest.NewRequest("GET", "/games", nil)
	if IsHTMXRequest(plainRequest) {
		t.Fatal("request without HX-Request was treated as htmx")
	}

	otherValue := httptest.NewRequest("GET", "/games", nil)
	otherValue.Header.Set("HX-Request", "false")
	if IsHTMXRequest(otherValue) {
		t.Fatal("HX-Request: false was treated as htmx")
	}
}
