package main

import (
	"log"
	"net/http"
	"os"
)

func newMux(st *State) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("GET /_test/export", st.handleExport)
	mux.HandleFunc("POST /_test/reset", st.handleReset)
	mux.HandleFunc("POST /_test/import", st.handleImport)
	mux.HandleFunc("POST /tokens", st.handleTokens)
	mux.HandleFunc("POST /releases", st.handleReleases)
	mux.HandleFunc("POST /advisories", st.handleAdvisories)
	mux.HandleFunc("POST /advisories/{id}/exploited", st.handleExploited)
	mux.HandleFunc("GET /advisories/{id}", st.handleGetAdvisory)
	mux.HandleFunc("POST /deployments/{id}/scans", st.handleScans)
	mux.HandleFunc("GET /deployments/{id}", st.handleGetDeployment)
	mux.HandleFunc("POST /deployments/{id}/changes", st.handleChanges)
	mux.HandleFunc("GET /exposures", st.handleExposures)
	mux.HandleFunc("POST /plans", st.handlePlans)
	mux.HandleFunc("GET /summary", st.handleSummary)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, 404, "not_found", "unknown endpoint")
	})
	return mux
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	dataDir := os.Getenv("DATA_DIR")
	if dataDir == "" {
		dataDir = "/data"
	}

	st, err := NewState(dataDir)
	if err != nil {
		log.Fatalf("init: %v", err)
	}

	srv := &http.Server{Addr: ":" + port, Handler: newMux(st)}
	log.Printf("listening on :%s, data dir %s", port, dataDir)
	log.Fatal(srv.ListenAndServe())
}
