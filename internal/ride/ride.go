// Package ride defines the booking capabilities provided by a ride network.
package ride

import "context"

type Location struct {
	Address   string  `json:"address"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}
type Passenger struct {
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Phone     string `json:"phone_number"`
}
type Journey struct {
	Pickup  Location  `json:"pickup"`
	Dropoff Location  `json:"dropoff"`
	Guest   Passenger `json:"guest"`
}
type Quote struct {
	ProductID     string `json:"product_id"`
	Product       string `json:"product"`
	FareID        string `json:"fare_id"`
	Price         string `json:"price"`
	Currency      string `json:"currency"`
	Expires       int64  `json:"expires"`
	PickupMinutes int    `json:"pickup_minutes"`
}
type Booking struct {
	Journey
	ProductID   string `json:"product_id"`
	FareID      string `json:"fare_id"`
	Reference   string `json:"expense_memo"`
	CallEnabled bool   `json:"call_enabled"`
}
type Trip struct {
	ID          string `json:"request_id"`
	Status      string `json:"status"`
	TrackingURL string `json:"rider_tracking_url"`
	Price       string `json:"client_fare"`
	Reference   string `json:"expense_memo"`
	Driver      struct {
		Name string `json:"name"`
	} `json:"driver"`
	Vehicle struct {
		Make  string `json:"make"`
		Model string `json:"model"`
		Plate string `json:"license_plate"`
	} `json:"vehicle"`
}
type Provider interface {
	// Scope identifies the provider account and environment owning the records.
	Scope() string
	Locations(context.Context, string) ([]Location, error)
	Quotes(context.Context, Journey) ([]Quote, error)
	Book(context.Context, Booking) (Trip, error)
	Get(context.Context, string) (Trip, error)
	Cancel(context.Context, string) error
}
