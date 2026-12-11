// A bookings API that can be told to misbehave, and a load generator for it.
//
//	bookings serve     the API on :8080, fault controls on :9090
//	bookings loadgen   steady traffic against -target
//
// The API holds nothing: it exists to be measured. Faults are set over HTTP on the admin
// port, which Traefik does not route, so a fault is never counted as a request.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
)

// Faults is what the service has been told to do wrong.
type Faults struct {
	// ErrorRate is the share of requests answered with 503, from 0 to 1.
	ErrorRate float64 `json:"error_rate"`
	// DelayRate is the share of requests held back by DelayMS, from 0 to 1.
	DelayRate float64 `json:"delay_rate"`
	// DelayMS is how long a delayed request waits, in milliseconds.
	DelayMS int `json:"delay_ms"`
}

// Validate reports the first value that is out of range.
func (f Faults) Validate() error {
	if f.ErrorRate < 0 || f.ErrorRate > 1 {
		return fmt.Errorf("error_rate must be between 0 and 1, got %v", f.ErrorRate)
	}
	if f.DelayRate < 0 || f.DelayRate > 1 {
		return fmt.Errorf("delay_rate must be between 0 and 1, got %v", f.DelayRate)
	}
	if f.DelayMS < 0 || f.DelayMS > 60_000 {
		return fmt.Errorf("delay_ms must be between 0 and 60000, got %d", f.DelayMS)
	}
	return nil
}

// Service is the API and its current faults. Roll returns a number in [0, 1); tests replace it.
type Service struct {
	mu     sync.RWMutex
	faults Faults
	Roll   func() float64
	Sleep  func(time.Duration)
}

func NewService() *Service {
	return &Service{Roll: rand.Float64, Sleep: time.Sleep}
}

func (s *Service) Faults() Faults {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.faults
}

func (s *Service) SetFaults(f Faults) error {
	if err := f.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.faults = f
	return nil
}

// API is what Traefik routes to.
func (s *Service) API() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /bookings", s.withFaults(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, []map[string]any{{"id": 1, "room": "Aspen", "from": "09:00", "to": "10:00"}})
	}))
	mux.HandleFunc("POST /bookings", s.withFaults(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusCreated, map[string]any{"id": 2})
	}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	return mux
}

// withFaults applies the delay first and the error second, so a failed request can also be slow.
func (s *Service) withFaults(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f := s.Faults()
		if f.DelayMS > 0 && s.Roll() < f.DelayRate {
			s.Sleep(time.Duration(f.DelayMS) * time.Millisecond)
		}
		if s.Roll() < f.ErrorRate {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "injected fault"})
			return
		}
		next(w, r)
	}
}

// Admin reads and sets the faults: GET /fault, PUT /fault?error_rate=0.2&delay_rate=1&delay_ms=800.
// A parameter that is left out is set to zero, so PUT /fault with no parameters clears everything.
func (s *Service) Admin() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /fault", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, s.Faults())
	})
	mux.HandleFunc("PUT /fault", func(w http.ResponseWriter, r *http.Request) {
		f, err := parseFaults(r)
		if err == nil {
			err = s.SetFaults(f)
		}
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		log.Printf("faults set: %+v", f)
		writeJSON(w, http.StatusOK, f)
	})
	return mux
}

func parseFaults(r *http.Request) (Faults, error) {
	var f Faults
	var err error
	q := r.URL.Query()
	if v := q.Get("error_rate"); v != "" {
		if f.ErrorRate, err = strconv.ParseFloat(v, 64); err != nil {
			return f, fmt.Errorf("error_rate: %w", err)
		}
	}
	if v := q.Get("delay_rate"); v != "" {
		if f.DelayRate, err = strconv.ParseFloat(v, 64); err != nil {
			return f, fmt.Errorf("delay_rate: %w", err)
		}
	}
	if v := q.Get("delay_ms"); v != "" {
		if f.DelayMS, err = strconv.Atoi(v); err != nil {
			return f, fmt.Errorf("delay_ms: %w", err)
		}
	}
	return f, nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	listen := fs.String("listen", ":8080", "address of the API")
	admin := fs.String("admin", ":9090", "address of the fault controls")
	_ = fs.Parse(args)

	s := NewService()
	errs := make(chan error, 2)
	go func() { errs <- http.ListenAndServe(*admin, s.Admin()) }()
	go func() { errs <- http.ListenAndServe(*listen, s.API()) }()
	log.Printf("bookings API on %s, fault controls on %s", *listen, *admin)
	return <-errs
}

// loadgen sends -rps requests a second, one write in five, and logs the status codes it saw
// every ten seconds. A request that gets no answer is logged as status 0.
func loadgen(args []string) error {
	fs := flag.NewFlagSet("loadgen", flag.ExitOnError)
	target := fs.String("target", "http://traefik/bookings", "URL to call")
	rps := fs.Float64("rps", 5, "requests per second")
	_ = fs.Parse(args)
	if *rps <= 0 || *rps > 1000 {
		return fmt.Errorf("rps must be above 0 and at most 1000, got %v", *rps)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	var mu sync.Mutex
	seen := map[int]int{}
	tick := time.NewTicker(time.Duration(float64(time.Second) / *rps))
	report := time.NewTicker(10 * time.Second)
	log.Printf("load: %v requests a second against %s", *rps, *target)
	for n := 0; ; n++ {
		select {
		case <-tick.C:
			method := http.MethodGet
			if n%5 == 4 {
				method = http.MethodPost
			}
			go func() {
				status := 0
				if req, err := http.NewRequest(method, *target, nil); err == nil {
					if res, err := client.Do(req); err == nil {
						status = res.StatusCode
						res.Body.Close()
					}
				}
				mu.Lock()
				seen[status]++
				mu.Unlock()
			}()
		case <-report.C:
			mu.Lock()
			log.Printf("last 10s by status: %v", seen)
			seen = map[int]int{}
			mu.Unlock()
		}
	}
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: bookings serve|loadgen [flags]")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve(os.Args[2:])
	case "loadgen":
		err = loadgen(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		log.Fatal(err)
	}
}
