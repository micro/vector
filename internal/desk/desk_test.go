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
	"sync"
	"testing"

	"github.com/micro/vector/internal/desk"
	"github.com/micro/vector/internal/services"
)

func TestOperatorJourney(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vector.db")
	db, err := services.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = services.Seed(db); err != nil {
		t.Fatal(err)
	}
	rt, err := services.Start(db, services.Approval{Token: "private-service-token"})
	if err != nil {
		t.Fatal(err)
	}
	handler := desk.New(rt.Client, "private-service-token")
	web := httptest.NewServer(handler)
	defer web.Close()
	defer rt.Close()
	defer db.Close()
	get := func() string {
		t.Helper()
		r, e := http.Get(web.URL + "/?case=VM-1042")
		if e != nil {
			t.Fatal(e)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		if r.StatusCode != 200 {
			t.Fatalf("get: %d %s", r.StatusCode, b)
		}
		return string(b)
	}
	body := get()
	for _, want := range []string{"Alex Morgan", "V-021", "sensor fault", "No AI investigation yet"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	field := func(name string) string {
		t.Helper()
		m := regexp.MustCompile(`name="` + name + `" value="([^"]+)"`).FindStringSubmatch(body)
		if len(m) != 2 {
			t.Fatalf("missing %s", name)
		}
		return m[1]
	}
	csrf := field("csrf")
	requestID := field("request_id")
	post := func(action string, values url.Values) string {
		t.Helper()
		r, e := http.PostForm(web.URL+"/cases/VM-1042/"+action, values)
		if e != nil {
			t.Fatal(e)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		if r.StatusCode != 200 {
			t.Fatalf("post %s: %d %s", action, r.StatusCode, b)
		}
		return string(b)
	}
	// Neither RPC clients nor cross-site forms may silently approve an action.
	var ride services.Ride
	if err := rt.Client.Call(context.Background(), rt.Client.NewRequest("vector.rides", "Rides.Replace", &services.Request{ID: "VM-1042"}), &ride); err == nil {
		t.Fatal("unapproved RPC accepted")
	}
	r, err := http.PostForm(web.URL+"/cases/VM-1042/replace", url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 403 {
		t.Fatalf("missing csrf: %d", r.StatusCode)
	}
	form := url.Values{"csrf": {csrf}}
	body = post("replace", form)
	if !strings.Contains(body, "VM-1042-R") {
		t.Fatal("replacement missing")
	}
	post("replace", form)
	message := url.Values{"csrf": {csrf}, "request_id": {requestID}, "message": {"Your replacement has been recorded."}}
	body = post("send", message)
	post("send", message)
	if !strings.Contains(body, "Your replacement has been recorded.") {
		t.Fatal("message missing")
	}
	// Concurrent retries of the same approval create one message.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Go(func() {
			r, e := http.PostForm(web.URL+"/cases/VM-1042/send", message)
			if e != nil {
				t.Error(e)
				return
			}
			r.Body.Close()
			if r.StatusCode != 200 {
				t.Errorf("retry: %d", r.StatusCode)
			}
		})
	}
	wg.Wait()
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM messages WHERE case_id='VM-1042'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("messages=%d", count)
	}
	// The idempotency key cannot authorise changed inputs.
	changed := url.Values{"csrf": {csrf}, "request_id": {requestID}, "message": {"Different message"}}
	r, err = http.PostForm(web.URL+"/cases/VM-1042/send", changed)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 502 || !strings.Contains(string(b), "Retry the same action") {
		t.Fatal("changed approval was not rejected")
	}
	body = post("resolve", form)
	if !strings.Contains(body, "Resolved by Demo operator") {
		t.Fatal("resolution missing")
	}
	// Reloading and reseeding the same database preserves the completed work.
	web.Close()
	rt.Close()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := services.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := services.Seed(reopened); err != nil {
		t.Fatal(err)
	}
	var c services.Case
	support := services.Support{DB: reopened}
	if err := support.Get(context.Background(), &services.Request{ID: "VM-1042"}, &c); err != nil {
		t.Fatal(err)
	}
	if c.Status != "resolved" || len(c.Messages) != 1 {
		t.Fatalf("state lost: %+v", c)
	}
	rides := services.Rides{DB: reopened}
	if err := rides.Get(context.Background(), &services.Request{ID: "VM-1042"}, &ride); err != nil {
		t.Fatal(err)
	}
	if ride.Replacement != "VM-1042-R" || ride.ApprovedBy != "Demo operator" {
		t.Fatalf("booking lost: %+v", ride)
	}
}

func TestBrowserBoundary(t *testing.T) {
	handler := desk.New(nil, "private")
	for _, tc := range []struct{ host, origin, token string }{
		{"attacker.example", "", ""},
		{"localhost", "https://attacker.example", ""},
		{"localhost", "", "wrong"},
	} {
		req := httptest.NewRequest("POST", "http://"+tc.host+"/cases/VM-1042/replace", strings.NewReader("csrf="+tc.token))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		rsp := httptest.NewRecorder()
		handler.ServeHTTP(rsp, req)
		if rsp.Code != 403 {
			t.Errorf("%+v: got %d", tc, rsp.Code)
		}
	}
}
