package services

import (
	"context"
	"database/sql"
	"github.com/micro/vector/internal/ride"
	"go-micro.dev/v6/errors"
	"sync"
	"time"
)

type Ride struct {
	ID          string `json:"id"`
	Passenger   string `json:"passenger"`
	Pickup      string `json:"pickup"`
	Destination string `json:"destination"`
	Vehicle     string `json:"vehicle"`
	Status      string `json:"status"`
	Event       string `json:"event"`
	Replacement string `json:"replacement"`
	ApprovedBy  string `json:"approved_by"`
	ApprovedAt  string `json:"approved_at"`
}
type Rides struct {
	Provider ride.Provider
	bookMu   sync.Mutex
	DB       *sql.DB
	Approval Approval
}

func (s *Rides) Get(ctx context.Context, req *Request, rsp *Ride) error {
	return recordError(s.DB.QueryRowContext(ctx, `SELECT id, passenger, pickup, destination, vehicle, status, event, replacement, approved_by, approved_at FROM rides WHERE id=?`, req.ID).Scan(&rsp.ID, &rsp.Passenger, &rsp.Pickup, &rsp.Destination, &rsp.Vehicle, &rsp.Status, &rsp.Event, &rsp.Replacement, &rsp.ApprovedBy, &rsp.ApprovedAt))
}

// Replace approves a simulated replacement for this ride, at most once.
// No real vehicle is reserved or dispatched.
func (s *Rides) Replace(ctx context.Context, req *Request, rsp *Ride) error {
	if err := s.Approval.Check(ctx); err != nil {
		return err
	}
	var ride Ride
	if err := s.Get(ctx, req, &ride); err != nil {
		return err
	}
	if ride.Status != "interrupted" {
		return errors.Conflict("vector", "only interrupted rides can be replaced")
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE rides SET replacement=?, approved_by='Demo operator', approved_at=? WHERE id=? AND replacement=''`, req.ID+"-R", time.Now().UTC().Format(time.RFC3339), req.ID)
	if err != nil {
		return recordError(err)
	}
	return s.Get(ctx, req, rsp)
}
