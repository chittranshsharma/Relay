// Package fakecrm is an in-memory duplicate-permitting provider for local faults.
package fakecrm

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
)

type Fault string

const (
	Drop        Fault = "drop"
	Absent      Fault = "absent"
	Late        Fault = "late"
	Lagging     Fault = "lagging"
	Unavailable Fault = "unavailable"
)

type Server struct {
	mu       sync.Mutex
	faults   []Fault
	rows     map[string][]string
	attempts map[string]Fault
}

func New(faults ...Fault) *Server {
	return &Server{faults: faults, rows: make(map[string][]string), attempts: make(map[string]Fault)}
}

// Count is an independent oracle. It is never exposed over HTTP.
func (s *Server) Count(tenant, lead string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rows[tenant+"/"+lead])
}

// FinishLate commits queued writes only when the test releases them.
func (s *Server) FinishLate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for path, f := range s.attempts {
		if f == Late {
			key := strings.TrimPrefix(path[:strings.LastIndex(path, "/")], "/create/")
			s.rows[key] = append(s.rows[key], path)
			s.attempts[path] = ""
		}
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	parts := strings.Split(path, "/")
	if len(parts) != 5 || parts[1] != "create" || (r.Method != "POST" && r.Method != "GET") {
		http.NotFound(w, r)
		return
	}
	key := parts[2] + "/" + parts[3]
	s.mu.Lock()
	defer s.mu.Unlock()
	fault, known := s.attempts[path]
	if r.Method == "POST" {
		fault = ""
		if len(s.faults) > 0 {
			fault, s.faults = s.faults[0], s.faults[1:]
		}
		s.attempts[path] = fault
		if fault != Absent && fault != Late {
			s.rows[key] = append(s.rows[key], path)
		}
		// Abort the HTTP exchange after recording the provider's decision.
		if fault != "" {
			panic(http.ErrAbortHandler)
		}
		known = true
	}
	freshness, settlement, count := "current", "settled", len(s.rows[key])
	if !known || fault == Late {
		settlement = "pending"
	}
	if fault == Unavailable {
		w.WriteHeader(503)
		return
	}
	if fault == Lagging {
		freshness, count = "lagging", 0
	}
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprintf(w, "%s %s %s %d", path, freshness, settlement, count)
}
