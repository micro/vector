package services

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/micro/vector/internal/ride"
	"go-micro.dev/v6/metadata"
)

type testProvider struct {
	calls atomic.Int32
	fail  bool
	scope string
}

func (p *testProvider) Scope() string {
	if p.scope != "" {
		return p.scope
	}
	return "uber:sandbox:org:run"
}
func (p *testProvider) Locations(context.Context, string) ([]ride.Location, error) { return nil, nil }
func (p *testProvider) Quotes(context.Context, ride.Journey) ([]ride.Quote, error) {
	return []ride.Quote{{ProductID: "x", Product: "UberX", FareID: "fare", Price: "£12", Expires: time.Now().Add(time.Minute).Unix()}}, nil
}
func (p *testProvider) Book(context.Context, ride.Booking) (ride.Trip, error) {
	p.calls.Add(1)
	if p.fail {
		return ride.Trip{}, errors.New("timeout after dispatch")
	}
	return ride.Trip{ID: "trip", Status: "processing"}, nil
}
func (p *testProvider) Get(context.Context, string) (ride.Trip, error) {
	return ride.Trip{ID: "trip", Status: "accepted"}, nil
}
func (p *testProvider) Cancel(context.Context, string) error { return nil }
func journey() ride.Journey {
	return ride.Journey{Pickup: ride.Location{Address: "Station", Latitude: 51.5, Longitude: -0.1}, Dropoff: ride.Location{Address: "Office", Latitude: 51.6, Longitude: -0.2}, Guest: ride.Passenger{FirstName: "Alex", LastName: "Morgan", Phone: "+447700900123"}}
}
func TestBookingApprovalAndRecovery(t *testing.T) {
	for _, uncertain := range []bool{false, true} {
		t.Run(map[bool]string{false: "confirmed", true: "timeout"}[uncertain], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "vector.db")
			db, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			p := &testProvider{fail: uncertain}
			s := &Rides{DB: db, Provider: p, Approval: Approval{Token: "approval"}}
			ctx := context.Background()
			approved := metadata.NewContext(ctx, map[string]string{"Vector-Approval": "approval"})
			var q Quote
			j := journey()
			if err = s.Quote(ctx, &j, &q); err != nil {
				t.Fatal(err)
			}
			req := &BookRequest{ID: q.ID, ProductID: "x"}
			var out Trip
			if err = s.Book(ctx, req, &out); err == nil || p.calls.Load() != 0 {
				t.Fatal("unapproved booking reached provider")
			}
			var wg sync.WaitGroup
			for i := 0; i < 5; i++ {
				wg.Go(func() {
					var result Trip
					if e := s.Book(approved, req, &result); e != nil {
						t.Error(e)
					}
				})
			}
			wg.Wait()
			if p.calls.Load() != 1 {
				t.Fatalf("provider booking calls=%d", p.calls.Load())
			}
			if err = s.Book(approved, &BookRequest{ID: q.ID, ProductID: "other"}, &out); err == nil {
				t.Fatal("changed booking accepted")
			}
			if err = db.Close(); err != nil {
				t.Fatal(err)
			}
			db, err = Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			s = &Rides{DB: db, Provider: p, Approval: Approval{Token: "approval"}}
			if err = s.Book(approved, req, &out); err != nil {
				t.Fatal(err)
			}
			if p.calls.Load() != 1 {
				t.Fatal("restart replayed booking")
			}
			if uncertain {
				if out.State != "booking_unconfirmed" {
					t.Fatal(out.State)
				}
				if err = s.Refresh(ctx, &Request{ID: q.ID}, &out); err == nil {
					t.Fatal("unknown trip refreshed without provider ID")
				}
			} else {
				if out.Provider.ID != "trip" {
					t.Fatal(out)
				}
				if err = s.Cancel(ctx, &Request{ID: q.ID}, &out); err == nil {
					t.Fatal("unapproved cancellation accepted")
				}
				if err = s.Cancel(approved, &Request{ID: q.ID}, &out); err != nil || out.Provider.Status != "rider_canceled" {
					t.Fatalf("cancel: %v %+v", err, out)
				}
			}
		})
	}
}
func TestQuoteCannotCrossEnvironmentOrExpiry(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "vector.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p := &testProvider{}
	s := &Rides{DB: db, Provider: p, Approval: Approval{Token: "approval"}}
	ctx := metadata.NewContext(context.Background(), map[string]string{"Vector-Approval": "approval"})
	j := journey()
	var q Quote
	var out Trip
	if err = s.Quote(ctx, &j, &q); err != nil {
		t.Fatal(err)
	}
	p.scope = "uber:live:org:"
	if err = s.Book(ctx, &BookRequest{ID: q.ID, ProductID: "x"}, &out); err == nil {
		t.Fatal("sandbox quote sent to live provider")
	}
	p.scope = ""
	if _, err = db.Exec(`UPDATE quotes SET data=json_set(data,'$.options[0].expires',1) WHERE id=?`, q.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.Book(ctx, &BookRequest{ID: q.ID, ProductID: "x"}, &out); err == nil {
		t.Fatal("expired fare accepted")
	}
	if p.calls.Load() != 0 {
		t.Fatal("provider called")
	}
}
