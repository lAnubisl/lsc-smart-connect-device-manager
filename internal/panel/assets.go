package panel

import (
	"embed"
	"html/template"
	"log"
	"net/http"
)

//go:embed templates/*.html static/*
var uiFiles embed.FS

var page = template.Must(template.New("page").ParseFS(uiFiles, "templates/*.html"))

func registerAssets(mux *http.ServeMux) {
	// Keep public URLs stable and serve only explicitly listed assets.
	for _, asset := range []struct{ name, contentType string }{
		{"htmx.min.js", "text/javascript; charset=utf-8"},
		{"panel.js", "text/javascript; charset=utf-8"},
		{"panel.css", "text/css; charset=utf-8"},
		{"plug-3202087.webp", "image/webp"},
		{"neon-strip.webp", "image/webp"},
	} {
		data, err := uiFiles.ReadFile("static/" + asset.name)
		if err != nil {
			panic(err)
		}
		mux.HandleFunc("GET /"+asset.name, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", asset.contentType)
			w.Write(data)
		})
	}
}

func render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := page.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("plug-web: render %s: %v", name, err)
	}
}
