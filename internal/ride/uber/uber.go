// Package uber implements Uber for Business Guest Rides.
package uber

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/micro/vector/internal/ride"
)

type Config struct {
	Token, ClientID, ClientSecret, Organization, RunID string
	Live                                               bool
}
type Client struct {
	config           Config
	http             *http.Client
	baseURL, authURL string
	mu               sync.Mutex
	token            string
	expires          time.Time
}

func FromEnv() (*Client, error) {
	c := Config{Token: os.Getenv("UBER_ACCESS_TOKEN"), ClientID: os.Getenv("UBER_CLIENT_ID"), ClientSecret: os.Getenv("UBER_CLIENT_SECRET"), Organization: os.Getenv("UBER_ORGANIZATION_ID"), RunID: os.Getenv("UBER_SANDBOX_RUN_ID")}
	switch os.Getenv("VECTOR_RIDES_MODE") {
	case "", "sandbox":
	case "live":
		c.Live = true
	default:
		return nil, fmt.Errorf("VECTOR_RIDES_MODE must be sandbox or live")
	}
	return New(c)
}
func New(c Config) (*Client, error) {
	if c.Organization == "" || (c.Token == "" && (c.ClientID == "" || c.ClientSecret == "")) {
		return nil, fmt.Errorf("configure Uber organisation and an access token or client credentials")
	}
	if !c.Live && c.RunID == "" {
		return nil, fmt.Errorf("sandbox requires UBER_SANDBOX_RUN_ID; see docs/uber.md")
	}
	base := "https://sandbox-api.uber.com"
	if c.Live {
		base = "https://api.uber.com"
	}
	return &Client{config: c, baseURL: base, authURL: "https://auth.uber.com/oauth/v2/token", token: c.Token, http: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *Client) Scope() string {
	mode := "sandbox"
	if c.config.Live {
		return "uber:live:" + c.config.Organization
	}
	return "uber:" + mode + ":" + c.config.Organization + ":" + c.config.RunID
}
func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && (c.config.Token != "" || time.Now().Before(c.expires)) {
		return c.token, nil
	}
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {c.config.ClientID}, "client_secret": {c.config.ClientSecret}, "scope": {"guests.trips"}}
	req, err := http.NewRequestWithContext(ctx, "POST", c.authURL, bytes.NewBufferString(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("Uber authentication unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("Uber authentication failed (HTTP %d)", res.StatusCode)
	}
	var token struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&token); err != nil || token.AccessToken == "" || token.ExpiresIn <= 60 {
		return "", fmt.Errorf("invalid Uber token response")
	}
	c.token = token.AccessToken
	c.expires = time.Now().Add(time.Duration(token.ExpiresIn-60) * time.Second)
	return c.token, nil
}

// call never retries a write. A transport failure may occur after Uber accepted it.
func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	token, err := c.accessToken(ctx)
	if err != nil {
		return err
	}
	var body bytes.Buffer
	if in != nil {
		if err = json.NewEncoder(&body).Encode(in); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-uber-organizationuuid", c.config.Organization)
	if !c.config.Live {
		req.Header.Set("x-uber-sandbox-runuuid", c.config.RunID)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("Uber response unavailable; the outcome of a write may be unknown")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("Uber returned HTTP %d; check access, availability and fare validity", res.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(out); err != nil {
		return fmt.Errorf("invalid Uber response")
	}
	return nil
}
func (c *Client) Quotes(ctx context.Context, j ride.Journey) ([]ride.Quote, error) {
	var result struct {
		Products []struct {
			Product struct {
				ID   string `json:"product_id"`
				Name string `json:"display_name"`
			} `json:"product"`
			Info struct {
				FareID  string `json:"fare_id"`
				NoCars  bool   `json:"no_cars_available"`
				Minutes int    `json:"pickup_estimate"`
				Fare    struct {
					ID       string `json:"fare_id"`
					Display  string `json:"display"`
					Currency string `json:"currency_code"`
					Expires  int64  `json:"expires_at"`
				} `json:"fare"`
			} `json:"estimate_info"`
		} `json:"product_estimates"`
	}
	// Do not transmit passenger details while obtaining prices.
	in := struct {
		Pickup  ride.Location `json:"pickup"`
		Dropoff ride.Location `json:"dropoff"`
	}{j.Pickup, j.Dropoff}
	if err := c.call(ctx, "POST", "/v1/guests/trips/estimates", in, &result); err != nil {
		return nil, err
	}
	quotes := []ride.Quote{}
	for _, p := range result.Products {
		fare := p.Info.FareID
		if fare == "" {
			fare = p.Info.Fare.ID
		}
		if p.Info.NoCars || p.Product.ID == "" || p.Product.Name == "" || p.Info.Fare.Currency == "" || fare == "" || p.Info.Fare.Display == "" || p.Info.Fare.Expires <= time.Now().Unix() {
			continue
		}
		quotes = append(quotes, ride.Quote{ProductID: p.Product.ID, Product: p.Product.Name, FareID: fare, Price: p.Info.Fare.Display, Currency: p.Info.Fare.Currency, Expires: p.Info.Fare.Expires, PickupMinutes: p.Info.Minutes})
	}
	return quotes, nil
}
func (c *Client) Book(ctx context.Context, b ride.Booking) (ride.Trip, error) {
	var t ride.Trip
	err := c.call(ctx, "POST", "/v1/guests/trips", b, &t)
	if err == nil && (t.ID == "" || t.Status == "") {
		err = fmt.Errorf("Uber did not confirm the trip identifier and status")
	}
	return t, err
}
func (c *Client) Get(ctx context.Context, id string) (ride.Trip, error) {
	var t ride.Trip
	err := c.call(ctx, "GET", "/v1/guests/trips/"+url.PathEscape(id), nil, &t)
	if err == nil && (t.ID != id || t.Status == "") {
		err = fmt.Errorf("Uber returned an incomplete or different trip")
	}
	return t, err
}
func (c *Client) Cancel(ctx context.Context, id string) error {
	return c.call(ctx, "DELETE", "/v1/guests/trips/"+url.PathEscape(id), nil, nil)
}

func (c *Client) Locations(ctx context.Context, query string) ([]ride.Location, error) {
	var result struct {
		Addresses []struct {
			Address   string  `json:"full_address"`
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"addresses"`
	}
	if err := c.call(ctx, "GET", "/v1/guests/address/autocomplete?query="+url.QueryEscape(query), nil, &result); err != nil {
		return nil, err
	}
	locations := []ride.Location{}
	for _, a := range result.Addresses {
		locations = append(locations, ride.Location{Address: a.Address, Latitude: a.Latitude, Longitude: a.Longitude})
	}
	return locations, nil
}
