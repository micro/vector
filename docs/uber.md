# Uber Guest Rides

Vector implements the Uber for Business Guest Rides API. You need an approved Uber application, the `guests.trips` scope and an organisation permitted to book rides. Publishing these APIs does not grant access to an account. Sandbox access may require Uber to whitelist the application.

## Sandbox setup

Set these variables in the environment running Vector:

```sh
export UBER_ORGANIZATION_ID='your-organisation-id'
export UBER_ACCESS_TOKEN='your-access-token'
export UBER_SANDBOX_RUN_ID='your-active-sandbox-run-id'
go run . -rides uber
```

Alternatively, set `UBER_CLIENT_ID` and `UBER_CLIENT_SECRET` instead of `UBER_ACCESS_TOKEN`. Vector obtains and caches an OAuth token using the client-credentials grant. If both are provided, the explicit access token takes precedence; replace it when it expires.

Create a sandbox run using [Uber's sandbox guide](https://developer.uber.com/docs/guest-rides/guides/sandbox) or their Postman collection. Use a route and product supported by that run, and keep the simulated driver online. Set the resulting run ID above. Uber sandbox runs expire; creating one and moving the simulated driver through acceptance, arrival and completion currently happen through Uber's tools, not Vector.

Vector sends the organisation header on all requests and the sandbox run header in sandbox mode. No automatic fallback to production occurs.

## Live mode

With production approval and billing configured in Uber, set:

```sh
export VECTOR_RIDES_MODE=live
go run . -rides uber
```

The app prominently labels live mode. Confirming a booking can dispatch a real vehicle and charge the configured organisation. Confirming cancellation can incur a fee. Passenger details are submitted to Uber when booking; address searches and route coordinates are submitted when searching and pricing.

Unset `VECTOR_RIDES_MODE` or set it to `sandbox` to return to sandbox. Sandbox requires an active run ID. Existing quotes and trips cannot cross accounts or environments.

## API coverage

| Capability | Endpoint |
| --- | --- |
| Address search | `GET /v1/guests/address/autocomplete` |
| Available rides and upfront prices | `POST /v1/guests/trips/estimates` |
| Book an on-demand ride | `POST /v1/guests/trips` |
| Read trip status | `GET /v1/guests/trips/{request_id}` |
| Cancel a ride | `DELETE /v1/guests/trips/{request_id}` |

Only available products with a non-expired upfront fare are offered. Booking uses the stored fare and product identifiers with the reviewed passenger and route. Vector does not silently accept a replacement fare. Scheduled rides, airport pickup-zone selection, receipts, tips, webhooks and automatic status polling are not implemented. Use ordinary on-demand pickup points for the first integration test.

## Uncertain outcomes

A local booking record is committed before contacting Uber. Vector does not assume the booking API supports a universal idempotency key, and it never automatically retries the create-trip request. If the connection fails, the provider rejects the request, the process stops or the response cannot be read, the saved booking remains unconfirmed.

Check Uber Central for the expense memo `vector:<booking-id>`. Do not create a fresh booking until you have established whether the original exists. Automatic reconciliation of a missing provider ID is not implemented. Known provider IDs can be refreshed through the app; uncertain cancellations can also be checked that way.

The service persists the result even when the browser disconnects, where possible. A process crash after provider acceptance but before saving its ID still requires the manual check above.

## Verification

Local contract and integration tests pass against an HTTP test server. An authorised Uber sandbox run and a live end-to-end ride have **not** been verified. Before relying on live mode, confirm address results, upfront pricing, booking, driver assignment, status changes, cancellation and organisation billing in your authorised account.

Provider documentation:

- [Authentication](https://developer.uber.com/docs/guest-rides/guides/authentication)
- [Address search](https://developer.uber.com/docs/guest-rides/references/api/v1/guest-address-autocomplete-get)
- [Estimates](https://developer.uber.com/docs/guest-rides/references/api/v1/guest-trips-estimates-post)
- [Create trip](https://developer.uber.com/docs/guest-rides/references/api/v1/guest-trips-post)
- [Read trip](https://developer.uber.com/docs/guest-rides/references/api/v1/guest-trips-request_id-get)
- [Cancel trip](https://developer.uber.com/docs/guest-rides/references/api/v1/guest-trips-request_id-delete)
