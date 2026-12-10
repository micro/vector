package desk

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/micro/vector/internal/ride"
	"github.com/micro/vector/internal/services"
	"go-micro.dev/v6/errors"
	"go-micro.dev/v6/metadata"
)

//go:embed booking.html
var bookingPage string
var bookingView = template.Must(template.New("booking").Funcs(template.FuncMap{"scopeLabel": func(scope string) string {
	if strings.HasPrefix(scope, "uber:live:") {
		return "Uber live"
	}
	return "Uber sandbox"
}, "locationValue": func(l ride.Location) string { b, _ := json.Marshal(l); return string(b) }}).Parse(bookingPage))

type bookingData struct {
	PickupOptions, DropoffOptions []ride.Location
	CSRF, Mode, Error             string
	Connected                     bool
	Journey                       ride.Journey
	Quote                         *services.Quote
	Trip                          *services.Trip
	Trips                         []services.Trip
}

func (d *Desk) bookingData() bookingData {
	mode := "Disconnected"
	if d.provider != nil {
		mode = "Uber sandbox"
		if strings.HasPrefix(d.provider.Scope(), "uber:live:") {
			mode = "Uber live"
		}
	}
	return bookingData{CSRF: d.csrf, Mode: mode, Connected: d.provider != nil}
}
func (d *Desk) renderBooking(w http.ResponseWriter, p bookingData, status int) {
	var b bytes.Buffer
	if err := bookingView.Execute(&b, p); err != nil {
		http.Error(w, "Unable to display booking", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = b.WriteTo(w)
}
func (d *Desk) booking(w http.ResponseWriter, r *http.Request) {
	p := d.bookingData()
	status := 200
	var trips services.Trips
	if err := d.call(r.Context(), "rides", "Rides.Trips", &services.Empty{}, &trips); err != nil {
		p.Error = "Ride service unavailable"
		status = 503
	} else {
		p.Trips = trips.Items
	}
	if id := r.PathValue("id"); id != "" {
		if strings.HasPrefix(r.URL.Path, "/quotes/") {
			var q services.Quote
			if err := d.call(r.Context(), "rides", "Rides.ReadQuote", &services.Request{ID: id}, &q); err != nil {
				p.Error = "Quote unavailable"
				status = 404
			} else {
				p.Quote = &q
				p.Journey = q.Journey
			}
		} else {
			var t services.Trip
			if err := d.call(r.Context(), "rides", "Rides.ReadTrip", &services.Request{ID: id}, &t); err != nil {
				p.Error = "Trip unavailable"
				status = 404
			} else {
				p.Trip = &t
			}
		}
	}
	d.renderBooking(w, p, status)
}
func (d *Desk) bookingForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", 400)
		return false
	}
	if r.PostForm.Get("csrf") != d.csrf {
		http.Error(w, "Refresh the page before submitting", 403)
		return false
	}
	return true
}
func (d *Desk) bookingError(w http.ResponseWriter, p bookingData, err error) {
	e := errors.Parse(err.Error())
	p.Error = e.Detail
	if p.Error == "" {
		p.Error = "The service could not confirm the result. Check your trip before submitting again."
	}
	code := int(e.Code)
	if code < 400 || code > 599 {
		code = 502
	}
	d.renderBooking(w, p, code)
}
func (d *Desk) quote(w http.ResponseWriter, r *http.Request) {
	if !d.bookingForm(w, r) {
		return
	}
	p := d.bookingData()
	j := ride.Journey{Guest: ride.Passenger{FirstName: strings.TrimSpace(r.PostForm.Get("first_name")), LastName: strings.TrimSpace(r.PostForm.Get("last_name")), Phone: strings.TrimSpace(r.PostForm.Get("phone"))}}
	if err := json.Unmarshal([]byte(r.PostForm.Get("pickup")), &j.Pickup); err != nil {
		http.Error(w, "Select a pickup address", 400)
		return
	}
	if err := json.Unmarshal([]byte(r.PostForm.Get("dropoff")), &j.Dropoff); err != nil {
		http.Error(w, "Select a destination", 400)
		return
	}
	p.Journey = j
	var q services.Quote
	if err := d.call(r.Context(), "rides", "Rides.Quote", &j, &q); err != nil {
		d.bookingError(w, p, err)
		return
	}
	http.Redirect(w, r, "/quotes/"+url.PathEscape(q.ID), 303)
}
func (d *Desk) book(w http.ResponseWriter, r *http.Request) {
	if !d.bookingForm(w, r) {
		return
	}
	p := d.bookingData()
	if r.PostForm.Get("confirm") != "yes" {
		p.Error = "Confirm the passenger, route and fare before booking."
		d.renderBooking(w, p, 400)
		return
	}
	ctx := metadata.NewContext(r.Context(), map[string]string{"Vector-Approval": d.approval})
	var t services.Trip
	req := services.BookRequest{ID: r.PostForm.Get("quote_id"), ProductID: r.PostForm.Get("product_id")}
	if err := d.call(ctx, "rides", "Rides.Book", &req, &t); err != nil {
		d.bookingError(w, p, err)
		return
	}
	http.Redirect(w, r, "/rides/"+url.PathEscape(t.ID), 303)
}
func (d *Desk) tripAction(w http.ResponseWriter, r *http.Request) {
	if !d.bookingForm(w, r) {
		return
	}
	method := "Rides.Refresh"
	switch r.PathValue("action") {
	case "refresh":
	case "cancel":
		if r.PostForm.Get("confirm") != "yes" {
			http.Error(w, "Confirm cancellation and possible fees", 400)
			return
		}
		method = "Rides.Cancel"
	default:
		http.NotFound(w, r)
		return
	}
	ctx := metadata.NewContext(r.Context(), map[string]string{"Vector-Approval": d.approval})
	var t services.Trip
	if err := d.call(ctx, "rides", method, &services.Request{ID: r.PathValue("id")}, &t); err != nil {
		p := d.bookingData()
		if t.ID != "" {
			p.Trip = &t
		}
		d.bookingError(w, p, err)
		return
	}
	http.Redirect(w, r, "/rides/"+url.PathEscape(t.ID), 303)
}

func (d *Desk) locations(w http.ResponseWriter, r *http.Request) {
	if !d.bookingForm(w, r) {
		return
	}
	p := d.bookingData()
	p.Journey = ride.Journey{Pickup: ride.Location{Address: r.PostForm.Get("pickup_address")}, Dropoff: ride.Location{Address: r.PostForm.Get("dropoff_address")}, Guest: ride.Passenger{FirstName: r.PostForm.Get("first_name"), LastName: r.PostForm.Get("last_name"), Phone: r.PostForm.Get("phone")}}
	var pickup, dropoff services.Locations
	if err := d.call(r.Context(), "rides", "Rides.Locations", &services.LocationQuery{Query: p.Journey.Pickup.Address}, &pickup); err != nil {
		d.bookingError(w, p, err)
		return
	}
	if err := d.call(r.Context(), "rides", "Rides.Locations", &services.LocationQuery{Query: p.Journey.Dropoff.Address}, &dropoff); err != nil {
		d.bookingError(w, p, err)
		return
	}
	if len(pickup.Items) == 0 || len(dropoff.Items) == 0 {
		p.Error = "No matching pickup or destination. Add the city or a more complete address."
		d.renderBooking(w, p, 200)
		return
	}
	p.PickupOptions = pickup.Items
	p.DropoffOptions = dropoff.Items
	d.renderBooking(w, p, 200)
}
