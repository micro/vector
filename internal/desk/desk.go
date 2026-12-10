// Package desk serves the local operations app over Vector's RPC services.
package desk

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"html/template"
	"net"
	"net/http"
	"net/url"

	"github.com/micro/vector/internal/ride"
	"github.com/micro/vector/internal/services"
	"go-micro.dev/v6/client"
	"go-micro.dev/v6/metadata"
)

//go:embed index.html
var page string
var view = template.Must(template.New("desk").Parse(page))

type Desk struct {
	client   client.Client
	approval string
	csrf     string
	provider ride.Provider
}

func New(c client.Client, approval string, providers ...ride.Provider) http.Handler {
	d := &Desk{client: c, approval: approval, csrf: rand.Text()}
	if len(providers) > 0 {
		d.provider = providers[0]
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("case") != "" {
			d.index(w, r)
		} else {
			d.booking(w, r)
		}
	})
	mux.HandleFunc("GET /operations", d.index)
	mux.HandleFunc("GET /rides/{id}", d.booking)
	mux.HandleFunc("GET /quotes/{id}", d.booking)
	mux.HandleFunc("POST /locations", d.locations)
	mux.HandleFunc("POST /quotes", d.quote)
	mux.HandleFunc("POST /rides/book", d.book)
	mux.HandleFunc("POST /rides/{id}/{action}", d.tripAction)
	mux.HandleFunc("POST /cases/{id}/{action}", d.action)
	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			http.Error(w, "Vector is a local application", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		protected.ServeHTTP(w, r)
	})
}
func (d *Desk) call(ctx context.Context, service, method string, req, rsp any) error {
	return d.client.Call(ctx, d.client.NewRequest("vector."+service, method, req), rsp)
}

type data struct {
	Cases     []services.Case
	Case      services.Case
	Ride      services.Ride
	Vehicle   services.Vehicle
	CSRF      string
	RequestID string
	Notice    string
	Error     string
}

func (d *Desk) index(w http.ResponseWriter, r *http.Request) {
	var list services.Cases
	if err := d.call(r.Context(), "support", "Support.List", &services.Empty{}, &list); err != nil {
		http.Error(w, "Support service unavailable. Please retry.", 503)
		return
	}
	if len(list.Items) == 0 {
		http.Error(w, "No scenarios found", 503)
		return
	}
	id := r.URL.Query().Get("case")
	if id == "" {
		id = list.Items[0].ID
	}
	p := data{Cases: list.Items, CSRF: d.csrf, RequestID: rand.Text()}
	if err := d.call(r.Context(), "support", "Support.Get", &services.Request{ID: id}, &p.Case); err != nil {
		http.Error(w, "Case unavailable", 404)
		return
	}
	if err := d.call(r.Context(), "rides", "Rides.Get", &services.Request{ID: p.Case.Ride}, &p.Ride); err != nil {
		p.Error = "Ride service unavailable. Actions are disabled; retry to refresh the evidence."
	}
	if p.Error == "" {
		if err := d.call(r.Context(), "fleet", "Fleet.Get", &services.Request{ID: p.Ride.Vehicle}, &p.Vehicle); err != nil {
			p.Error = "Fleet service unavailable. Actions are disabled; retry to refresh the evidence."
		}
	}
	switch r.URL.Query().Get("done") {
	case "replace":
		p.Notice = "Replacement recorded. No real vehicle was dispatched."
	case "send":
		p.Notice = "Message recorded. No real message was sent."
	case "resolve":
		p.Notice = "Incident resolved."
	}
	if r.URL.Query().Get("failed") == "1" {
		p.Error = "The action could not be confirmed. Check the saved records before retrying. Repeating the same booking or message request will not duplicate it."
	}
	var out bytes.Buffer
	if err := view.Execute(&out, p); err != nil {
		http.Error(w, "Unable to display the incident", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = out.WriteTo(w)
}
func (d *Desk) action(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", 400)
		return
	}
	if r.PostForm.Get("csrf") != d.csrf {
		http.Error(w, "Refresh the page before submitting", 403)
		return
	}
	id := r.PathValue("id")
	action := r.PathValue("action")
	// Only the browser's explicit approval receives the private service credential.
	ctx := metadata.NewContext(r.Context(), map[string]string{"Vector-Approval": d.approval})
	var err error
	switch action {
	case "replace":
		var rsp services.Ride
		err = d.call(ctx, "rides", "Rides.Replace", &services.Request{ID: id}, &rsp)
	case "send":
		var rsp services.Message
		err = d.call(ctx, "support", "Support.Send", &services.Message{CaseID: id, RequestID: r.PostForm.Get("request_id"), Body: r.PostForm.Get("message")}, &rsp)
	case "resolve":
		var rsp services.Case
		err = d.call(ctx, "support", "Support.Resolve", &services.Request{ID: id}, &rsp)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		// Keep the submitted message and request ID so a retry is safe after a lost response.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadGateway)
		_ = failure.Execute(w, map[string]string{"ID": id, "Action": action, "CSRF": d.csrf, "RequestID": r.PostForm.Get("request_id"), "Message": r.PostForm.Get("message")})
		return
	}
	http.Redirect(w, r, "/?case="+url.QueryEscape(id)+"&done="+action, http.StatusSeeOther)
}

var failure = template.Must(template.New("failure").Parse(`<!doctype html><html lang="en"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Action not confirmed · Vector</title><body><h1>Action not confirmed</h1><p>The service could not confirm the result. Check the incident before retrying. A successful booking or message will not be duplicated by this retry.</p><a href="/?case={{.ID}}">Check incident</a><form method="post" action="/cases/{{.ID}}/{{.Action}}"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="request_id" value="{{.RequestID}}"><input type="hidden" name="message" value="{{.Message}}"><button>Retry the same action</button></form></body></html>`))
