package uber

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/micro/vector/internal/ride"
)

func TestGuestRidesContract(t *testing.T) {
	var tokenCalls, bookCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/token" {
			tokenCalls.Add(1)
			_ = r.ParseForm()
			if r.PostForm.Get("grant_type") != "client_credentials" || r.PostForm.Get("scope") != "guests.trips" || r.PostForm.Get("client_secret") != "secret" {
				t.Error("incorrect OAuth request")
			}
			_, _ = w.Write([]byte(`{"access_token":"test-token","expires_in":3600}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("x-uber-organizationuuid") != "org" || r.Header.Get("x-uber-sandbox-runuuid") != "run" {
			t.Error("missing authentication or environment headers")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/guests/address/autocomplete":
			if r.URL.Query().Get("query") != "Central & Station" {
				t.Error("address query not encoded")
			}
			_, _ = w.Write([]byte(`{"addresses":[{"full_address":"Central Station","latitude":51.5,"longitude":-0.1}]}`))
		case "POST /v1/guests/trips/estimates":
			var input map[string]json.RawMessage
			_ = json.NewDecoder(r.Body).Decode(&input)
			if input["pickup"] == nil || input["dropoff"] == nil || input["guest"] != nil {
				t.Error("estimate must contain route, not passenger")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"product_estimates": []any{
				map[string]any{"product": map[string]any{"product_id": "uber-x", "display_name": "UberX"}, "estimate_info": map[string]any{"fare_id": "fare", "pickup_estimate": 4, "fare": map[string]any{"display": "£12.00", "currency_code": "GBP", "expires_at": time.Now().Add(time.Minute).Unix()}}},
				map[string]any{"product": map[string]any{"product_id": "unavailable"}, "estimate_info": map[string]any{"no_cars_available": true}},
			}})
		case "POST /v1/guests/trips":
			bookCalls.Add(1)
			var input ride.Booking
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
			}
			if input.FareID != "fare" || input.ProductID != "uber-x" || input.Reference != "vector:test" || !input.CallEnabled || input.Guest.Phone != "+447700900123" {
				t.Errorf("unexpected booking: %+v", input)
			}
			_, _ = w.Write([]byte(`{"request_id":"trip","status":"processing"}`))
		case "GET /v1/guests/trips/trip":
			_, _ = w.Write([]byte(`{"request_id":"trip","status":"accepted","driver":{"name":"Driver"},"vehicle":{"make":"Car","model":"Model","license_plate":"TEST"}}`))
		case "DELETE /v1/guests/trips/trip":
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected endpoint %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c, err := New(Config{ClientID: "client", ClientSecret: "secret", Organization: "org", RunID: "run"})
	if err != nil {
		t.Fatal(err)
	}
	c.baseURL = server.URL
	c.authURL = server.URL + "/token"
	ctx := context.Background()
	locations, err := c.Locations(ctx, "Central & Station")
	if err != nil || len(locations) != 1 {
		t.Fatalf("locations: %v %v", locations, err)
	}
	j := ride.Journey{Pickup: locations[0], Dropoff: ride.Location{Address: "Office", Latitude: 51.6, Longitude: -0.2}, Guest: ride.Passenger{FirstName: "Alex", LastName: "Morgan", Phone: "+447700900123"}}
	quotes, err := c.Quotes(ctx, j)
	if err != nil || len(quotes) != 1 || quotes[0].Price != "£12.00" {
		t.Fatalf("quotes: %v %v", quotes, err)
	}
	trip, err := c.Book(ctx, ride.Booking{Journey: j, ProductID: quotes[0].ProductID, FareID: quotes[0].FareID, Reference: "vector:test", CallEnabled: true})
	if err != nil || trip.ID != "trip" {
		t.Fatalf("book: %v %v", trip, err)
	}
	trip, err = c.Get(ctx, trip.ID)
	if err != nil || trip.Vehicle.Plate != "TEST" {
		t.Fatalf("get: %v %v", trip, err)
	}
	if err = c.Cancel(ctx, trip.ID); err != nil {
		t.Fatal(err)
	}
	if tokenCalls.Load() != 1 || bookCalls.Load() != 1 {
		t.Fatal("unexpected token refresh or booking retry")
	}
}

func TestWriteFailureIsNotRetriedOrLeaked(t *testing.T) {
	for _, body := range []string{`{"private":"test-secret"}`, `not-json`, `{"status":"processing"}`} {
		t.Run(body, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); _, _ = w.Write([]byte(body)) }))
			defer server.Close()
			c, _ := New(Config{Token: "test-secret", Organization: "org", RunID: "run"})
			c.baseURL = server.URL
			_, err := c.Book(context.Background(), ride.Booking{})
			if err == nil || strings.Contains(err.Error(), "test-secret") || calls.Load() != 1 {
				t.Fatalf("error=%v calls=%d", err, calls.Load())
			}
		})
	}
}
func TestEnvironment(t *testing.T) {
	if _, err := New(Config{Token: "token", Organization: "org"}); err == nil {
		t.Fatal("sandbox run required")
	}
	c, err := New(Config{Token: "token", Organization: "org", RunID: "run"})
	if err != nil {
		t.Fatal(err)
	}
	if c.baseURL != "https://sandbox-api.uber.com" {
		t.Fatal("default must be sandbox")
	}
	live, err := New(Config{Token: "token", Organization: "org", Live: true})
	if err != nil {
		t.Fatal(err)
	}
	if live.baseURL != "https://api.uber.com" || live.Scope() == c.Scope() {
		t.Fatal("live and sandbox must be distinct")
	}
}

func TestBookingTimeoutIsNotRetried(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(80 * time.Millisecond)
		w.WriteHeader(201)
	}))
	defer server.Close()
	c, _ := New(Config{Token: "token", Organization: "org", RunID: "run"})
	c.baseURL = server.URL
	c.http.Timeout = 20 * time.Millisecond
	if _, err := c.Book(context.Background(), ride.Booking{}); err == nil {
		t.Fatal("expected timeout")
	}
	if calls.Load() != 1 {
		t.Fatal("booking was retried")
	}
}
