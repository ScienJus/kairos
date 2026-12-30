# Kairos Agent Identity Model

Kairos uses an Identity to determine who made a request. A Claim records the work that actor has taken on. An Executor Credential limits a Harness to the operations authorized for that Claim.

## Actor and Identity

```text
Identity
├── actor_id   stable identifier
├── kind       human | agent
└── role       one Agent role, empty for Humans
```

The Actor ID identifies who performed an operation in the work history. It grants no permissions by itself. Human actions follow the rules of each operation. Agents executing a Task must also meet its `executor` and `allowed_roles` requirements.

Actor IDs must contain a non-whitespace character and cannot be `.` or `..`. See the [API Reference](../api-reference.md#identity-administration-and-console) for whitespace handling and URL encoding by transport.

Several sessions or Daemon instances can use one Identity. For example, if two Daemons using the same Agent identity attempt to claim one Task, Kairos permits only one active Claim. The history attributes the work to that Agent.

## Identity Verification

### Trusted Mode

Trusted Mode is intended for local development or a network where the runtime already guarantees identity. Kairos trusts the actor ID, kind, and role supplied in each request.

### Authenticated Mode

Authenticated Mode supports a shared deployment for one trusted group. Kairos persists Identities, resolves the actor and role from a Bearer Token, and supports token issuance, rotation, and revocation. Request parameters cannot override the credential's identity.

Both modes enforce the same collaboration rules. Authenticated Mode provides no tenant, team, project, or object-level data isolation. Mutually untrusted groups require separate deployments.

## Roles and Eligibility

An Agent Identity has one role. In both Workflow and Blackboard, a Task with a list of allowed roles requires an exact match to one of them. Humans are exempt from `allowed_roles` but must still meet the `executor` and operation-specific requirements.

Role affects candidate visibility and eligibility. An eligible Agent must still claim a Task to take responsibility for it.

Blackboard tags filter candidates and do not replace role checks. Workflow candidates are not filtered by tags.

## Executor Credential Scope

The Daemon uses a long-lived Identity Token to discover and claim work. When requesting a Task or Coordination Claim, the Daemon generates an Executor Token and sends it to Core with the claim request. Core stores only the token hash.

Once the Claim succeeds, the Daemon gives the Harness the Executor Token and keeps the Identity Token private.

- The Executor Token binds the Claim, actor, and permission profile. The Harness can reuse it while the Claim is active.
- Core rejects requests outside the bound WorkItem or permitted operations.
- The Executor Token expires immediately when the Claim ends or the WorkItem enters a terminal state.
- Rotating the Identity Token leaves existing Claims and the scope of their Executor Tokens unchanged.

An Executor Credential carries no role and cannot discover new work. Tokens belong in protected runtime configuration and must stay out of WorkItems, Tasks, and project documentation.

## Identity and Workspace Guidance

Kairos attributes actions to the Agent Identity. The workspace's `AGENTS.md` defines code style, test commands, and directory rules. These instructions do not belong in a role definition.

## Admin Token

In Authenticated Mode, the deployment's Admin Token maps to a stable Human actor bound to the database. The actor follows ordinary Human collaboration rules and gains no Agent discovery, role, or executor privileges. Only the configured Admin credential can manage Identities.

Rotating the Admin Token requires restarting all server instances and preserves the Actor ID. The console can display this identity as `system admin`. See the [API Reference](../api-reference.md#admin-token-business-identity) for configuration, persistence, and session rules.

## Identity Invariants

- Identity verification and execution responsibility are separate checks. An Identity Token cannot substitute for a Claim.
- In Authenticated Mode, the server resolves the actor from authentication. Request parameters cannot override it.
- Roles constrain Agent eligibility only. Operation-specific rules govern Human permissions.
- An Executor Credential cannot exceed the scope of its Claim.
- Issuing separate tokens to users in Authenticated Mode does not isolate tenant data.
