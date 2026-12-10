# Vector Mobility

A reference platform for a fictional autonomous ride-hailing company, built with [Go Micro](https://github.com/micro/go-micro).

Passengers book rides. Fleet managers look after vehicles. Operations teams handle disruptions. Apps give each person a workspace, agents help them investigate and act, and services own the business records and rules.

**Status: first standalone implementation.** The operations desk runs locally with three Go Micro RPC services and persistent simulated records. You can review incidents, approve a replacement, record a passenger message and resolve a case. AI investigation, passenger and fleet-manager apps, and MCP access are still planned. This is not a customer deployment or an autonomous driving system.

## Run locally

Requires Go 1.26 or later and a C compiler (SQLite uses CGO).

```sh
git clone https://github.com/micro/vector.git
cd vector
go run .
```

Open **http://127.0.0.1:8080**. No Mu server, model key or external infrastructure is required. One executable starts the web app and the Rides, Fleet and Support RPC services, using a shared in-memory registry. Each RPC server listens only on loopback.

Open **VM-1042**, review the passenger request and the ride and vehicle records, then approve a replacement. Write and approve a passenger message separately, and resolve the incident when finished. VM-1043 contains conflicting fleet reports; VM-1044 already has a replacement.

All actions are simulated. The interface identifies the user as **Demo operator**; it has no login or production identity integration. It intentionally accepts only a loopback listen address. For a remote server, use an SSH tunnel rather than publishing this unauthenticated demo.

```sh
go build -o vector .
./vector -address 127.0.0.1:8080 -data data/vector.db
```

Records, approval attribution and outcomes survive restarts in `data/vector.db`. Restarting does not reset scenarios. To start fresh without deleting saved work, use a new database path, for example `-data data/fresh.db`. Run only one Vector process per database.

![Vector operations desk](docs/operations.png)

## Development

```sh
go test -race ./...
go vet ./...
go build ./...
```

The integration test starts the real RPC services and drives the HTTP interface. It covers approval enforcement, cross-origin protection, repeated and concurrent submissions, changed message inputs, resolution and persistence after reopening the database.

The next step is an operations agent that reads these same services and presents evidence. It will not receive the desk's private action-approval credential. First establish the manual experience; then measure whether the agent improves it.

## Product direction

The following research and architecture describe the intended platform. The delivery stages include work that is not implemented yet.

## What existing platforms show

Research reviewed on 10 December 2026. These are observations from public sources, not a reconstruction of either company's private architecture. The implications for Vector are our design choices.

| Evidence | Implication for Vector |
| --- | --- |
| Waymo's passenger experience on Uber includes requesting a ride, accepting a Waymo match, unlocking the vehicle and contacting support. [1] | A passenger app needs a trip lifecycle and a route to help. Chat alone is insufficient. Vector will simulate trips, not unlock vehicles. |
| The September 2024 Waymo–Uber announcement assigns fleet management, cleaning, repair and depot operations to Uber, while Waymo operates the Driver and provides roadside assistance and certain rider support. [2] | Passenger demand, fleet operations and driving are separate responsibilities, potentially owned by different organisations. Model their integration explicitly. |
| Waymo describes fleet response as humans providing context when requested by the Driver. The Driver evaluates that information and remains in control. [3] | Business agents must not become vehicle controllers. A reported vehicle fault is evidence to investigate, not permission for an agent to move a vehicle. |
| Uber describes AV Mission Control as a fleet dashboard with vehicle status and operational insight. [4] | Fleet managers need a vehicle-centred workspace, distinct from the passenger app and the incident desk. |
| Uber's 2021 fulfillment rearchitecture describes explicit entity behaviour, coordinated transactions and persisted post-commit work. [5] | Ride state and action reliability belong in ordinary software. An agent's conversation cannot be the source of truth for a booking or its outcome. |

“Fleet response agent” in Waymo's article refers to a human operator. These sources do not establish that Waymo or Uber uses language-model agents for the work proposed here. The historical engineering article informs the design; it does not establish Uber's current internal topology.

Vector explores the business platform around a fleet: booking, visibility, assistance and operations. It does not attempt to reproduce autonomous driving, remote vehicle assistance or Uber's infrastructure scale.

## Who uses it

| App | Main experience | Agent assistance | Delivery |
| --- | --- | --- | --- |
| **Passenger** | Request a simulated ride, see its progress, report a problem and receive updates. | Later: answer trip questions and open a support case using only that passenger's records. | Second stage. Initial passenger actions are seeded scenarios. |
| **Fleet manager** | See vehicle availability and faults, inspect history and track maintenance work. | Later: summarise recurring faults and propose work for review. | Third stage. Initial fleet data is read-only. |
| **Operations** | Triage incidents, inspect related rides and vehicles, approve recovery actions and resolve cases. | Investigate evidence, explain uncertainty and prepare actions. | First stage. |

These can start as views within one web application. They do not need separate frontend projects or deployments. Each has a different task and access scope; a passenger must never receive the operations team's view merely by asking an agent.

The first user is an operations specialist handling a disrupted ride. The intended developer audience is a platform team adding agents to existing systems. They should be able to run Vector and replace one simulated service with their own implementation without replacing the apps or agent.

The product hypothesis is that an agent can reduce investigation work while preserving control over actions. That needs testing with operators. There are no measured savings or customer results yet.

## Proposed architecture

This is **Vector's target architecture**, not a diagram of Waymo or Uber. The first build implements the operations path and the three named services. Passenger and fleet-manager views follow after that path works.

```mermaid
flowchart TD
    subgraph Apps["Apps"]
        Passenger["Passenger"]
        FleetApp["Fleet manager"]
        Operations["Operations"]
    end

    Passenger --> API["Authenticated app API"]
    FleetApp --> API
    Operations --> API
    API --> Services
    API --> Agent["Operations agent"]
    Agent --> Model["Configured model endpoint"]
    Agent --> Services

    External["External agent client"] --> MCP["Authenticated MCP gateway"]
    MCP --> Services

    subgraph Services["Business services: authorisation and action rules"]
        Rides["Rides"]
        Fleet["Fleet"]
        Support["Support"]
    end

    Simulator["Scenario simulator"] --> Fleet
    Simulator --> Rides
    Services --> Records["Service-owned records and action history"]
```

Apps and agents call the same business capabilities. The app API handles browser sessions and presentation; each service still checks the caller's authority. The MCP gateway exposes a deliberately selected set of those capabilities to external clients, not unrestricted access to every registered endpoint.

The operations agent reads services, presents evidence and proposes actions. It cannot grant itself approval. An operator's approval is tied to the exact action and inputs; editing those inputs requires approval again. Services enforce this regardless of whether a request arrives from the app, another service or MCP.

A model endpoint supplies inference. It does not own ride state or execute database writes. A hosted model may receive business data included in an investigation; a deployment must make that data flow clear. Running the apps locally does not by itself make the platform private or sovereign.

The diagram shows logical ownership, not a requirement for a separate process or database server per box. Services may share a database installation while owning their own records. Other components access those records through service interfaces.

## Services behind the platform

| Service | Owns | First build | Later extension |
| --- | --- | --- | --- |
| **Rides** | Ride lifecycle, journey events and replacement bookings. | Read seeded rides; create an approved replacement once; retain its outcome. | Passenger booking and cancellation, dispatch integration and trip progress. |
| **Fleet** | Vehicle availability, reported faults and their timestamps and sources. | Read simulated status and fault history. | Telemetry ingestion, maintenance status and availability rules. |
| **Support** | Cases, passenger correspondence and resolution history. | Investigate a case, record reviewed messages and explicitly resolve it. Messages remain simulated. | Passenger help requests, escalation and external support integrations. |

Further domains become necessary as the platform grows, but are not three more agents or a required collection of microservices on day one:

| Domain | Responsibility and boundary |
| --- | --- |
| **Identity and access** | Passenger and staff identities, roles and fleet scope. Initial demo identities must be clearly labelled; production authentication is required before a real pilot. |
| **Dispatch** | Match eligible vehicles to rides and reserve capacity. Deterministic eligibility and reservation rules, not language-model judgement. Initially replacement bookings are simulated records without a real vehicle allocation. |
| **Maintenance and depots** | Work orders, charging, cleaning and return-to-service checks. Fleet availability must reflect authoritative work status. |
| **Notifications** | Deliver approved messages through a provider and record delivery results. Support owns the conversation; delivery failure is a separate outcome. |
| **Payments** | Fares, payment records and refunds. Refund proposals would require service-enforced permissions and approval, just like bookings. |

Vehicle telemetry and driving commands are different interfaces. A later integration could import status from a fleet operator; this does not imply permission to control its vehicles.

For updates, services should publish events after recording the underlying state. An event such as `ride.interrupted` can create or update a support case. Retried delivery must not create duplicate cases. Apps can refresh from authoritative records; an event is a notification of change, not a second source of truth.

## The first complete journey

Start with **VM-1042: ride interrupted**. The simulator records an early end to a ride and a reported vehicle fault. A support case contains the passenger's request for help. No replacement exists.

1. The operator opens the incident desk and selects **Investigate**, or asks what happened to the ride.
2. The agent reads the ride, fleet and support records. Its findings link to those records and show their timestamps. It distinguishes a reported fault from a confirmed diagnosis.
3. The agent proposes a replacement and drafts a passenger message. The operator can ask follow-up questions, edit, reject or approve each action separately.
4. Rides validates approval, checks the current ride state and records the replacement. Repeating the request, including after a restart, returns the existing result rather than creating another ride.
5. Support records the separately approved message. A message failure does not undo the replacement or imply it failed. The operator sees each outcome and can retry only the unfinished action.
6. The operator explicitly resolves the incident. The action history retains the evidence, reviewed inputs, approver and results.

The later passenger app would show that same replacement and correspondence. The fleet-manager app would show the affected vehicle and any maintenance work. They would not maintain their own competing copies of ride or vehicle state.

The operator must also be able to complete the task manually. Chat assists investigation; incident lists, details, forms and approval controls remain normal application features.

## Agent responsibilities

Start with **one operations agent**, not an agent for each service. Its task spans several services because the problem spans several services.

A later passenger assistant would have a materially different identity and permissions. A fleet assistant may become useful for maintenance investigations, but a dashboard filter or deterministic alert does not need an agent. Add agents when there is a distinct task and access boundary, not to mirror the organisation chart.

Agent-to-agent delegation is not needed for the first journey. If introduced later, the receiving agent must retain the originating user's scope, and its conclusions still need service evidence. Delegation cannot bypass approval.

## Running it and replacing integrations

The initial delivery target is one locally runnable application with seeded records and one documented startup command. Browsing and manual actions should work without a model key. Agent investigation requires a configured provider; any scripted demonstration mode must be visibly labelled.

Whether the initial packaging uses one process or a small set of processes should be settled during implementation and documented with a tested command. Logical service boundaries must survive that choice. Separate processes need a shared discovery configuration; isolated in-memory registries cannot discover one another.

A developer should be able to replace the simulated Fleet implementation with an adapter for an existing fleet API while preserving its service contract. The same approach applies to ticketing and ride systems. We should prove this with one adapter before claiming general integration support.

External agents connect through the MCP gateway. Internal components use service calls. Neither path creates a second set of business rules or broader access rights.

## What comes from Go Micro

Go Micro provides the framework concepts: apps, agents, services, model access, communication, discovery and a gateway. Vector must assemble and validate those capabilities against a real application journey.

Business schemas, simulation, role-specific screens, permissions, approval records and reliable action handling are **Vector implementation work**. A framework does not automatically supply their correctness, production security or deployment operations.

Changes proposed upstream should address concrete limitations encountered here and remain useful outside ride-hailing. Mu is a separate personal-assistant application using the same foundations; Vector does not require Mu.

## Delivery and acceptance

| Stage | Deliverable | Evidence that it works |
| --- | --- | --- |
| **1. Operations** | One app, one agent and Rides, Fleet and Support. | An operator completes the interrupted-ride investigation, reviews evidence and executes only approved actions. |
| **2. Passenger** | Booking, trip status and help views over the existing services. | A simulated passenger raises a problem and sees the resolution made in Operations. |
| **3. Fleet** | Vehicle status and maintenance views; one replaceable integration. | A vehicle's reported issue and work status remain consistent across Fleet and Operations. |
| **4. Pilot** | Real identity integration, deployment, backups, monitoring and a limited external service connection. | A partner's operators can test a bounded task with agreed access and measurable outcomes. |

Stage 1 must include three repeatable scenarios: clear evidence of an interruption, missing or conflicting fleet data, and a replacement that already exists. Unavailable services must be visible, and absent evidence must not become invented facts.

Before calling it ready, verify a fresh installation, manual completion without a model, evidence-linked investigation, rejected unapproved actions, persistence across restart, duplicate prevention, partial failure handling and MCP access with the same permissions. Resetting scenarios must be straightforward. Publish a recording of the actual experience and its limitations.

Measure setup difficulties, task completion, unsupported claims, duplicate actions and unauthorised actions. A successful demo establishes technical behaviour; comparison with operators' existing work in a real pilot establishes value.

We will not start with a workflow editor, a new flow abstraction, model hosting or a complete enterprise console. Ordinary service calls and persisted action state are sufficient to test the first journey. Broader coordination requirements should come from observed failures and real use.

## Sources

1. [Waymo on Uber](https://waymo.com/waymo-on-uber/) — passenger journey and support entry points; accessed 10 December 2026.
2. [Waymo and Uber expand partnership](https://waymo.com/blog/2024/09/waymo-and-uber-expand-partnership/) — 13 September 2024 announcement describing the operating responsibilities for the Austin and Atlanta expansion.
3. [Fleet response: Lending a helpful hand to Waymo’s autonomously driven vehicles](https://waymo.com/blog/2024/05/fleet-response/) — 21 May 2024 description of human fleet response and the Driver's responsibility.
4. [Uber Autonomous Solutions](https://www.uber.com/us/en/autonomous/) — public product description including AV Mission Control; accessed 10 December 2026.
5. [Uber's Fulfillment Platform: Ground-up Re-architecture](https://www.uber.com/us/en/blog/fulfillment-platform-rearchitecture/) — 27 July 2021 engineering account of transaction, state and post-commit execution design.
