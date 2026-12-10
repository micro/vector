package services

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/micro/vector/internal/ride"
	"go-micro.dev/v6/errors"
)

type Quote struct {
	ID      string       `json:"id"`
	Scope   string       `json:"scope"`
	Journey ride.Journey `json:"journey"`
	Options []ride.Quote `json:"options"`
}
type BookRequest struct {
	ID        string `json:"id"`
	ProductID string `json:"product_id"`
}
type Trip struct {
	ApprovedBy string     `json:"approved_by"`
	ApprovedAt string     `json:"approved_at"`
	ID         string     `json:"id"`
	Quote      Quote      `json:"quote"`
	Option     ride.Quote `json:"option"`
	State      string     `json:"state"`
	Provider   ride.Trip  `json:"provider"`
	Updated    string     `json:"updated"`
}
type Trips struct {
	Items []Trip `json:"items"`
}

var phone = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

func validateJourney(j ride.Journey) error {
	for _, l := range []ride.Location{j.Pickup, j.Dropoff} {
		if strings.TrimSpace(l.Address) == "" || len(l.Address) > 300 || math.IsNaN(l.Latitude) || math.IsNaN(l.Longitude) || math.IsInf(l.Latitude, 0) || math.IsInf(l.Longitude, 0) || math.Abs(l.Latitude) > 90 || math.Abs(l.Longitude) > 180 {
			return errors.BadRequest("vector", "provide an address and valid coordinates for both locations")
		}
	}
	if j.Pickup.Latitude == j.Dropoff.Latitude && j.Pickup.Longitude == j.Dropoff.Longitude {
		return errors.BadRequest("vector", "pickup and destination must differ")
	}
	if strings.TrimSpace(j.Guest.FirstName) == "" || strings.TrimSpace(j.Guest.LastName) == "" || len([]rune(j.Guest.FirstName)) > 45 || len([]rune(j.Guest.LastName)) > 45 || !phone.MatchString(j.Guest.Phone) {
		return errors.BadRequest("vector", "provide passenger names and an international phone number, for example +447700900123")
	}
	return nil
}
func (s *Rides) connected() error {
	if s.Provider == nil {
		return errors.New("vector", "Uber is not configured; see docs/uber.md", 503)
	}
	return nil
}
func (s *Rides) Quote(ctx context.Context, j *ride.Journey, out *Quote) error {
	if err := s.connected(); err != nil {
		return err
	}
	if err := validateJourney(*j); err != nil {
		return err
	}
	options, err := s.Provider.Quotes(ctx, *j)
	if err != nil {
		return errors.New("vector", err.Error(), 502)
	}
	if len(options) == 0 {
		return errors.NotFound("vector", "no available rides with a valid upfront fare; try another route or refresh later")
	}
	*out = Quote{ID: rand.Text(), Scope: s.Provider.Scope(), Journey: *j, Options: options}
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO quotes(id,data) VALUES(?,?)`, out.ID, string(b))
	return recordError(err)
}
func (s *Rides) ReadQuote(ctx context.Context, req *Request, out *Quote) error {
	var b string
	if err := s.DB.QueryRowContext(ctx, `SELECT data FROM quotes WHERE id=?`, req.ID).Scan(&b); err != nil {
		return recordError(err)
	}
	return json.Unmarshal([]byte(b), out)
}
func (s *Rides) ReadTrip(ctx context.Context, req *Request, out *Trip) error {
	var b string
	if err := s.DB.QueryRowContext(ctx, `SELECT data FROM bookings WHERE id=?`, req.ID).Scan(&b); err != nil {
		return recordError(err)
	}
	return json.Unmarshal([]byte(b), out)
}
func (s *Rides) Trips(ctx context.Context, _ *Empty, out *Trips) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT data FROM bookings ORDER BY rowid DESC LIMIT 100`)
	if err != nil {
		return recordError(err)
	}
	defer rows.Close()
	out.Items = []Trip{}
	for rows.Next() {
		var b string
		var t Trip
		if err = rows.Scan(&b); err != nil {
			return err
		}
		if err = json.Unmarshal([]byte(b), &t); err != nil {
			return err
		}
		out.Items = append(out.Items, t)
	}
	return rows.Err()
}
func (s *Rides) saveTrip(t *Trip) error {
	// Persist the provider outcome even if the browser disconnects after dispatch.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	t.Updated = time.Now().UTC().Format(time.RFC3339)
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE bookings SET data=? WHERE id=?`, string(b), t.ID)
	return recordError(err)
}
func (s *Rides) Book(ctx context.Context, req *BookRequest, out *Trip) error {
	if err := s.Approval.Check(ctx); err != nil {
		return err
	}
	if err := s.connected(); err != nil {
		return err
	}
	s.bookMu.Lock()
	defer s.bookMu.Unlock()
	var q Quote
	if err := s.ReadQuote(ctx, &Request{ID: req.ID}, &q); err != nil {
		return err
	}
	if q.Scope != s.Provider.Scope() {
		return errors.Conflict("vector", "provider account or environment changed; obtain a new quote")
	}
	var existing Trip
	err := s.ReadTrip(ctx, &Request{ID: req.ID}, &existing)
	if err == nil {
		if existing.Option.ProductID != req.ProductID {
			return errors.Conflict("vector", "this quote already has a booking for a different product")
		}
		*out = existing
		return nil
	}
	if errors.Parse(err.Error()).Code != 404 {
		return err
	}
	var option ride.Quote
	for _, o := range q.Options {
		if o.ProductID == req.ProductID {
			option = o
			break
		}
	}
	if option.FareID == "" || option.Expires <= time.Now().Unix() {
		return errors.Conflict("vector", "fare expired or unavailable; obtain and approve a new quote")
	}
	*out = Trip{ApprovedBy: "Local operator", ApprovedAt: time.Now().UTC().Format(time.RFC3339), ID: q.ID, Quote: q, Option: option, State: "booking_unconfirmed", Updated: time.Now().UTC().Format(time.RFC3339)}
	b, _ := json.Marshal(out)
	// Claim before the network request. An unknown outcome is never automatically resubmitted.
	if _, err = s.DB.ExecContext(ctx, `INSERT INTO bookings(id,data) VALUES(?,?)`, out.ID, string(b)); err != nil {
		return recordError(err)
	}
	trip, callErr := s.Provider.Book(ctx, ride.Booking{Journey: q.Journey, ProductID: option.ProductID, FareID: option.FareID, Reference: "vector:" + q.ID, CallEnabled: true})
	if callErr == nil {
		out.Provider = trip
		out.State = "booked"
	}
	if err = s.saveTrip(out); err != nil {
		return err
	}
	// Return the persisted uncertain state for operator reconciliation, not a retry prompt.
	return nil
}
func (s *Rides) Refresh(ctx context.Context, req *Request, out *Trip) error {
	if err := s.connected(); err != nil {
		return err
	}
	s.bookMu.Lock()
	defer s.bookMu.Unlock()
	if err := s.ReadTrip(ctx, req, out); err != nil {
		return err
	}
	if out.Quote.Scope != s.Provider.Scope() {
		return errors.Conflict("vector", "connect the provider account and environment that owns this trip")
	}
	if out.Provider.ID == "" {
		return errors.Conflict("vector", "booking outcome is unknown; check Uber Central using the Vector reference before booking again")
	}
	trip, err := s.Provider.Get(ctx, out.Provider.ID)
	if err != nil {
		return errors.New("vector", err.Error(), 502)
	}
	out.Provider = trip
	out.State = "booked"
	return s.saveTrip(out)
}
func (s *Rides) Cancel(ctx context.Context, req *Request, out *Trip) error {
	if err := s.Approval.Check(ctx); err != nil {
		return err
	}
	if err := s.connected(); err != nil {
		return err
	}
	s.bookMu.Lock()
	defer s.bookMu.Unlock()
	if err := s.ReadTrip(ctx, req, out); err != nil {
		return err
	}
	if out.Quote.Scope != s.Provider.Scope() {
		return errors.Conflict("vector", "connect the provider account and environment that owns this trip")
	}
	if out.Provider.ID == "" {
		return errors.Conflict("vector", "no confirmed provider trip to cancel")
	}
	if out.State == "cancellation_unconfirmed" {
		return errors.Conflict("vector", "refresh provider status before attempting cancellation again")
	}
	switch out.Provider.Status {
	case "rider_canceled", "driver_canceled", "completed", "no_drivers_available":
		return nil
	}
	out.State = "cancellation_unconfirmed"
	if err := s.saveTrip(out); err != nil {
		return err
	}
	if err := s.Provider.Cancel(ctx, out.Provider.ID); err == nil {
		out.Provider.Status = "rider_canceled"
		out.State = "booked"
	}
	return s.saveTrip(out)
}

type LocationQuery struct {
	Query string `json:"query"`
}
type Locations struct {
	Items []ride.Location `json:"items"`
}

func (s *Rides) Locations(ctx context.Context, req *LocationQuery, out *Locations) error {
	if err := s.connected(); err != nil {
		return err
	}
	query := strings.TrimSpace(req.Query)
	if len([]rune(query)) < 4 || len(query) > 300 {
		return errors.BadRequest("vector", "enter an address of at least four characters, including the city")
	}
	var err error
	out.Items, err = s.Provider.Locations(ctx, query)
	if err != nil {
		return errors.New("vector", err.Error(), 502)
	}
	return nil
}
