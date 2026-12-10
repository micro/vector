# Vector Mobility

Book and manage rides with an app backed by [Go Micro](https://github.com/micro/go-micro) services.

Vector connects to Uber for Business Guest Rides for address search, fare estimates, booking, trip status and cancellation. It runs as one executable with a browser interface and persistent records. No Mu server is required.

**Status:** an early, locally hosted reference product. The provider integration is implemented and tested against local HTTP fixtures based on Uber's documentation. It has not yet been verified with an authorised Uber sandbox account or a paid ride. Uber access is required; autonomous vehicle availability is not guaranteed.

## Run

Requires Go 1.26 or later and a C compiler for SQLite.

```sh
git clone https://github.com/micro/vector.git
cd vector
go run .
```

Open **http://127.0.0.1:8080**. Without provider credentials, booking is disconnected and the operations demo remains available.

To connect Uber, follow [the setup guide](docs/uber.md), then run:

```sh
go run . -rides uber
```

Sandbox is the default. Production requires explicitly selecting live mode. Credentials stay on the server.

## Book a ride

1. Enter the pickup, destination and passenger details.
2. Choose the exact addresses returned by Uber.
3. Review available rides and their upfront fares.
4. Confirm the passenger, route and price to book.
5. Open the saved trip to refresh its status or confirm cancellation.

Live rides are billed to the configured Uber organisation. The passenger must agree to the booking and sharing their details with Uber. Cancellation fees may apply. Vector is a booking interface; Uber fulfils the ride.

A quote can produce only one booking in Vector. Repeated submissions return its saved outcome. If Uber's response is lost, Vector preserves the uncertain result and does not automatically resubmit. Check Uber Central using the displayed expense reference before booking again.

![Vector booking app](docs/booking.png)

## Operations demo

The **Operations demo** link opens three seeded incidents backed by the Rides, Fleet and Support services. Review ride and vehicle records, approve a simulated replacement, record a simulated passenger message and resolve the case.

These scenarios are kept separate from provider bookings. Demo replacements do not call Uber, and demo messages are not sent. Fleet telemetry and AI investigation are not connected yet.

## Deployment and data

```sh
go build -o vector .
./vector -rides uber -address 127.0.0.1:8080 -data data/vector.db
```

One process starts the web application and three Go Micro RPC services with a shared in-memory registry. The application uses the same RPC interfaces that future agents can use. Service mutations require a private approval credential held by the web application.

This version is for one trusted local operator. It has no user login and only accepts loopback addresses. Use an SSH tunnel for access to your own server; do not expose it publicly. Records include passenger contact details, so protect and back up the database directory.

Records survive restarts. Use a different database path for fresh scenarios. Run only one process per database. Quotes and trips are tied to the provider organisation and environment that created them; sandbox records cannot be booked against production.

## Development

```sh
go test -race ./...
go vet ./...
go build ./...
```

Tests cover the HTTP-to-RPC booking journey, Uber request and response formats, OAuth token reuse, approvals, expired fares, duplicate submissions, uncertain outcomes after restart and environment isolation. They use local test providers, never paid rides.

See [architecture and research](docs/architecture.md) for the broader direction. Next are a verified Uber sandbox journey, an operations agent using these services, and integration of real trip disruptions into the operations desk.
