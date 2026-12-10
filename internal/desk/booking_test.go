package desk_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/micro/vector/internal/desk"
	"github.com/micro/vector/internal/ride"
	"github.com/micro/vector/internal/services"
)

type bookingProvider struct {
	booked    atomic.Int32
	cancelled atomic.Bool
}

func (*bookingProvider) Scope() string { return "uber:sandbox:test:run" }
func (*bookingProvider) Locations(_ context.Context, q string) ([]ride.Location, error) {
	l := ride.Location{Address: q, Latitude: 51.5, Longitude: -0.1}
	if q == "Office London" {
		l.Latitude = 51.6
	}
	return []ride.Location{l}, nil
}
func (*bookingProvider) Quotes(context.Context, ride.Journey) ([]ride.Quote, error) {
	return []ride.Quote{{ProductID: "uber-x", Product: "UberX", FareID: "fare-1", Price: "£12.00", Currency: "GBP", Expires: time.Now().Add(time.Minute).Unix()}}, nil
}
func (p *bookingProvider) Book(_ context.Context, b ride.Booking) (ride.Trip, error) {
	p.booked.Add(1)
	return ride.Trip{ID: "provider-trip", Status: "processing", Reference: b.Reference}, nil
}
func (p *bookingProvider) Get(context.Context, string) (ride.Trip, error) {
	s := "accepted"
	if p.cancelled.Load() {
		s = "rider_canceled"
	}
	return ride.Trip{ID: "provider-trip", Status: s}, nil
}
func (p *bookingProvider) Cancel(context.Context, string) error { p.cancelled.Store(true); return nil }

func TestBookingBrowserForms(t *testing.T) {
	db, err := services.Open(filepath.Join(t.TempDir(), "vector.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	provider := &bookingProvider{}
	runtime, err := services.Start(db, services.Approval{Token: "approval"}, provider)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	server := httptest.NewServer(desk.New(runtime.Client, "approval", provider))
	defer server.Close()
	request := func(path string, form url.Values) (string, int) {
		t.Helper()
		var r *http.Response
		var err error
		if form == nil {
			r, err = http.Get(server.URL + path)
		} else {
			r, err = http.PostForm(server.URL+path, form)
		}
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return string(b), r.StatusCode
	}
	body, status := request("/", nil)
	if status != 200 || !strings.Contains(body, "Where do you need to go?") {
		t.Fatal(body)
	}
	csrf := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(body)[1]
	guest := url.Values{"csrf": {csrf}, "first_name": {"Alex"}, "last_name": {"Morgan"}, "phone": {"+447700900123"}, "pickup_address": {"Station London"}, "dropoff_address": {"Office London"}}
	body, status = request("/locations", guest)
	if status != 200 || !strings.Contains(body, "Confirm the locations") {
		t.Fatal(body)
	}
	guest.Set("pickup", `{"address":"Station London","latitude":51.5,"longitude":-0.1}`)
	guest.Set("dropoff", `{"address":"Office London","latitude":51.6,"longitude":-0.1}`)
	body, status = request("/quotes", guest)
	if status != 200 || !strings.Contains(body, "£12.00") {
		t.Fatal(body)
	}
	id := regexp.MustCompile(`name="quote_id" value="([^"]+)"`).FindStringSubmatch(body)[1]
	book := url.Values{"csrf": {csrf}, "quote_id": {id}, "product_id": {"uber-x"}}
	_, status = request("/rides/book", book)
	if status != 400 || provider.booked.Load() != 0 {
		t.Fatal("booked without confirmation")
	}
	book.Set("confirm", "yes")
	body, status = request("/rides/book", book)
	if status != 200 || !strings.Contains(body, "provider-trip") {
		t.Fatal(body)
	}
	request("/rides/book", book)
	if provider.booked.Load() != 1 {
		t.Fatal("duplicate ride")
	}
	body, status = request("/rides/"+id+"/refresh", url.Values{"csrf": {csrf}})
	if status != 200 || !strings.Contains(body, "accepted") {
		t.Fatal(body)
	}
	_, status = request("/rides/"+id+"/cancel", url.Values{"csrf": {csrf}})
	if status != 400 || provider.cancelled.Load() {
		t.Fatal("cancelled without confirmation")
	}
	body, status = request("/rides/"+id+"/cancel", url.Values{"csrf": {csrf}, "confirm": {"yes"}})
	if status != 200 || !strings.Contains(body, "rider_canceled") {
		t.Fatal(body)
	}
}
