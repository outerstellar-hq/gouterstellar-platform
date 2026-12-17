package ui

import (
	"bytes"
	"strings"
	"testing"
	"testing/fstest"
)

func TestShellLoadsDeferredScriptsInHead(t *testing.T) {
	renderer, err := NewRenderer(Options{
		Templates: fstest.MapFS{"page.html": &fstest.MapFile{Data: []byte(`{{define "application-content"}}<p>content</p>{{end}}`)}},
		Patterns:  []string{"page.html"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var rendered bytes.Buffer
	shell := Shell{Title: "Games", ProductName: "Example", Stylesheets: []string{"/assets/app.css"}, Scripts: []string{"/assets/htmx.min.js"}}
	if err := renderer.Render(&rendered, shell, nil); err != nil {
		t.Fatal(err)
	}
	head, _, found := strings.Cut(rendered.String(), "</head>")
	if !found {
		t.Fatal("rendered shell has no head")
	}
	if want := `<script src="/assets/htmx.min.js" defer></script>`; !strings.Contains(head, want) {
		t.Fatalf("head missing %q:\n%s", want, head)
	}
	if strings.Index(head, "/assets/app.css") > strings.Index(head, "/assets/htmx.min.js") {
		t.Fatal("scripts must follow stylesheets in the head")
	}
}

func TestShellRejectsCrossOriginScript(t *testing.T) {
	for _, script := range []string{"https://cdn.example.com/htmx.js", "//cdn.example.com/htmx.js", "htmx.js"} {
		shell := Shell{Title: "Games", ProductName: "Example", Scripts: []string{script}}
		if err := shell.Validate(); err == nil {
			t.Fatalf("script %q was accepted", script)
		}
	}
}
