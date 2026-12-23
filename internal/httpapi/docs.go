package httpapi

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed openapi.yaml
var openAPISpec []byte

//go:embed swaggerui swaggerui/fonts
var swaggerUIFiles embed.FS

func swaggerStaticHandler() http.Handler {
	sub, err := fs.Sub(swaggerUIFiles, "swaggerui")
	if err != nil {
		panic(err)
	}
	return http.StripPrefix("/swagger/", http.FileServer(http.FS(sub)))
}

func (s *Server) openAPI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(openAPISpec)
}

func (s *Server) swaggerUI(w http.ResponseWriter, _ *http.Request) {
	page, err := swaggerUIFiles.ReadFile("swaggerui/index.html")
	if err != nil {
		http.Error(w, "swagger ui unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(page)
}
