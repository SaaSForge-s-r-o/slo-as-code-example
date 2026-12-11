package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// sequence returns the given rolls in order, then 0.999 (no fault) for ever.
func sequence(rolls ...float64) func() float64 {
	i := 0
	return func() float64 {
		if i >= len(rolls) {
			return 0.999
		}
		i++
		return rolls[i-1]
	}
}

func get(h http.Handler, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestHealthyServiceAnswers(t *testing.T) {
	s := NewService()
	if got := get(s.API(), "GET", "/bookings").Code; got != http.StatusOK {
		t.Errorf("GET /bookings = %d, want 200", got)
	}
	if got := get(s.API(), "POST", "/bookings").Code; got != http.StatusCreated {
		t.Errorf("POST /bookings = %d, want 201", got)
	}
}

func TestErrorRateFailsThatShareOfRequests(t *testing.T) {
	s := NewService()
	if err := s.SetFaults(Faults{ErrorRate: 0.2}); err != nil {
		t.Fatal(err)
	}
	// No delay is set, so each request rolls once: 0.19 is under 0.2 and fails, 0.2 is not.
	s.Roll = sequence(0.19, 0.2)
	if got := get(s.API(), "GET", "/bookings").Code; got != http.StatusServiceUnavailable {
		t.Errorf("roll 0.19 with error_rate 0.2 = %d, want 503", got)
	}
	if got := get(s.API(), "GET", "/bookings").Code; got != http.StatusOK {
		t.Errorf("roll 0.2 with error_rate 0.2 = %d, want 200", got)
	}
}

func TestDelayHoldsTheRequestAndStillAnswers(t *testing.T) {
	s := NewService()
	var slept time.Duration
	s.Sleep = func(d time.Duration) { slept += d }
	if err := s.SetFaults(Faults{DelayRate: 1, DelayMS: 800}); err != nil {
		t.Fatal(err)
	}
	if got := get(s.API(), "GET", "/bookings").Code; got != http.StatusOK {
		t.Errorf("delayed request = %d, want 200", got)
	}
	if slept != 800*time.Millisecond {
		t.Errorf("slept %v, want 800ms", slept)
	}
}

func TestHealthCheckIgnoresFaults(t *testing.T) {
	s := NewService()
	if err := s.SetFaults(Faults{ErrorRate: 1}); err != nil {
		t.Fatal(err)
	}
	if got := get(s.API(), "GET", "/healthz").Code; got != http.StatusOK {
		t.Errorf("GET /healthz with error_rate 1 = %d, want 200", got)
	}
}

func TestAdminSetsReadsAndClearsFaults(t *testing.T) {
	s := NewService()
	if got := get(s.Admin(), "PUT", "/fault?error_rate=0.5&delay_rate=1&delay_ms=300").Code; got != http.StatusOK {
		t.Fatalf("PUT /fault = %d, want 200", got)
	}
	if got, want := s.Faults(), (Faults{ErrorRate: 0.5, DelayRate: 1, DelayMS: 300}); got != want {
		t.Errorf("faults = %+v, want %+v", got, want)
	}
	if got := get(s.Admin(), "PUT", "/fault").Code; got != http.StatusOK {
		t.Fatalf("PUT /fault without parameters = %d, want 200", got)
	}
	if got := s.Faults(); got != (Faults{}) {
		t.Errorf("faults after clearing = %+v, want none", got)
	}
}

func TestAdminRefusesValuesOutOfRange(t *testing.T) {
	s := NewService()
	for _, query := range []string{"error_rate=1.5", "error_rate=-0.1", "delay_rate=2", "delay_ms=-1", "delay_ms=abc", "error_rate=lots"} {
		if got := get(s.Admin(), "PUT", "/fault?"+query).Code; got != http.StatusBadRequest {
			t.Errorf("PUT /fault?%s = %d, want 400", query, got)
		}
	}
	if got := s.Faults(); got != (Faults{}) {
		t.Errorf("a refused request changed the faults to %+v", got)
	}
}

func TestAdminIsNotServedByTheAPI(t *testing.T) {
	s := NewService()
	if got := get(s.API(), "PUT", "/fault?error_rate=1").Code; got != http.StatusNotFound {
		t.Errorf("PUT /fault on the API port = %d, want 404", got)
	}
}
