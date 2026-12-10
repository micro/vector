# Vector Mobility

An operations desk for a fictional autonomous ride-hailing company, built with [Go Micro](https://github.com/micro/go-micro).

Vector demonstrates how an app, an agent and business services work together: an operator investigates an interrupted ride, reviews a proposed response and approves the next action.

**Status: product development brief. No application has been implemented yet.** All rides, passengers and vehicle events will be simulated. This is a reference application, not a customer case study.

## The problem

A passenger's ride stops before reaching its destination. The operations team needs to establish what happened, help the passenger and record the resolution.

The relevant information sits in different systems: ride history, fleet status and support records. An operator has to piece those records together before deciding what to do.

Vector puts that investigation and the resulting actions in one place. An agent gathers evidence and prepares a response. Services remain responsible for business records and actions; an operator decides whether to proceed.

## Who it is for

The application is designed for an operations specialist handling disrupted rides.

The reference implementation is for developers and platform teams exploring how to add agents to existing business software. They should be able to understand the experience, run it locally and replace a demonstration service with their own system.

The hypothesis is that an agent can reduce the work of gathering information without removing control over business decisions. That needs to be tested with real users; this project makes no claims about time saved or commercial results.

## The first experience

An operator opens the operations desk and sees an incident list. Each incident shows its ride, current status and latest update.

They open **VM-1042: ride interrupted** and select **Investigate**, or ask:

> What happened to this ride, and how should we help the passenger?

The agent reads the ride history, vehicle status and related support case. The seeded records show that the ride ended early following a reported vehicle fault. The passenger has requested assistance and no replacement has been booked.

The investigation presents:

- A short explanation, with links to the records supporting it.
- What is still unknown, including whether the reported fault has been independently confirmed.
- A proposal to book a replacement ride.
- A passenger message ready for review.

The operator can ask a follow-up question, edit the message, approve an action or reject it. Booking a replacement and sending a message are separate approvals.

After approval, the appropriate service performs the action. The app shows the actual result and records who approved it. A failed message does not make a successful replacement booking disappear, and retrying must not create another booking.

The incident stays open until the operator explicitly resolves it.

## Apps, agents and services

| Component | Responsibility |
| --- | --- |
| **Operations app** | Incident list, ride details, investigation, approvals and action history. |
| **Operations agent** | Gather evidence, explain findings, answer follow-up questions and propose actions. |
| **Rides service** | Ride records, journey events and replacement bookings. |
| **Fleet service** | Vehicle status and reported faults. Read-only in this application. |
| **Support service** | Support cases, simulated passenger messages and incident resolution. |
| **MCP gateway** | Expose selected service capabilities to an external agent. |

The first version has one operations agent. The services own state and enforce the rules; they are useful without the agent.

The same services should be usable from the app, through RPC and through MCP. An external MCP client must respect the same action permissions and approval requirements. Connecting through a different interface must not bypass them.

Approval must apply to the specific action and inputs the operator reviewed. Changing those inputs requires approval again. These rules belong in the application and services, not just in the agent's instructions.

## What we will build first

One app, one agent and three services, with three repeatable scenarios:

| Scenario | Expected behaviour |
| --- | --- |
| Interrupted ride with clear records | Explain the evidence and propose a replacement and passenger response. Execute only approved actions. |
| Missing or conflicting vehicle information | Identify the uncertainty and request further investigation. Do not invent a cause. |
| Replacement already booked | Find the existing booking and avoid creating another, including after a retry or restart. |

The interface should have an incident list and a detail view containing the investigation and action history. Chat supports the work; it is not the whole application.

A fresh installation should open a populated dashboard through one documented startup command. Browsing the records should not require a model key. Running an investigation should require a configured provider, with clear setup guidance. Any scripted demonstration mode must be visibly labelled.

All application records should remain in the local deployment. If a hosted model is selected, the documentation must explain which information is sent to it. Local hosting alone is not a claim that no data leaves the system.

## When the first version is ready

- A developer can start the application from a fresh checkout and open the seeded incidents.
- An operator can complete the VM-1042 investigation without leaving the app.
- Findings link to supporting records; unavailable services and missing evidence are reported clearly.
- No replacement booking or passenger message occurs before its specific approval.
- Repeated requests do not duplicate actions. Restarting preserves records, approvals and completed results.
- An operator can inspect the service calls, approvals, outcomes and failures behind an investigation.
- An external MCP client can inspect the same records without gaining additional permissions.
- The three scenarios can be reset and checked against expected outcomes.

We will record setup difficulties, completion of each scenario, unsupported claims and duplicate or unauthorised actions. A successful demonstration establishes technical behaviour; a real customer pilot is needed to establish business value.

## Boundaries

Vector does not drive vehicles, dispatch real fleets or send real passenger messages. Vehicle status is simulated, and the fleet service provides no vehicle-control tools.

The first version does not include a workflow editor, an agent per department, billing, a model-hosting system or an enterprise administration console.

We will start with ordinary service calls and explicit action state. Requirements for durable coordination should emerge from the scenarios before introducing a workflow abstraction.

## Relationship to Go Micro and Mu

Vector is a separate reference application. Its business logic belongs here. Any changes proposed to Go Micro should address a concrete limitation encountered while building it and remain useful outside this example.

Mu remains a personal assistant application using the same foundations. Vector demonstrates a different use: adding agents to business operations, including applications that already have their own interface and services. Running Vector should not require Mu.

## Development sequence

1. Build the incident desk and services with seeded data. Verify the operator can perform the task manually.
2. Add the agent's investigation, evidence links and follow-up questions.
3. Add action proposals, approval enforcement, persistence and duplicate prevention.
4. Verify the same service capabilities through an external MCP client.
5. Publish a short recording and walkthrough, including failures and limitations.

The first article should show the operator's experience before explaining the architecture. It should be labelled as a fictional reference implementation throughout.

The next commercial step is to show the working application to teams whose operators investigate problems across several systems, then find one willing to test the approach against a real service. Their needs should determine what becomes reusable platform functionality.
