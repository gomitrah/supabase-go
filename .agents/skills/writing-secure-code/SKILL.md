---
name: writing-secure-code
description: "Guides security in code and docs that handle the project key, an end user's token or data, or that shape what reaches an error or a log - the transport, redirects, requests built from caller input, error text, log emissions, WithHTTPClient, WithLogger, AccessTokenProvider, GetClaims, sessions and SessionStore, shared caches and locks, plus examples, walkthroughs and test fixtures that show a key, token or password. Use alongside the skill that owns the change whenever it touches any of those, when adding a suppression such as #nosec, when fixing or reviewing a reported vulnerability or scanner finding and when answering a security review."
---

The following documents will be helpful:

| Document | For |
| -------- | --- |
| [`.github/README.md`](../../../.github/README.md#security) | The Security section: what the SDK promises its users. Check each promise a change touches against the code. |
| [`DEVELOPMENT.md`](../../../DEVELOPMENT.md#secure-design-and-coding) | The Secure Design and Coding section: where credentials travel, what a log emission and an error may hold, how caller input is treated, failing closed, credentials in examples and tests, suppressions and how a vulnerability is fixed and reported. Also the Concurrency rule on locks across I/O and the Commentary exception for security controls. |
| [`decisions.md`](../../../decisions.md) | The records "The project key travels only on the `apikey` header, never on `Authorization`", "The client presumes neither a deployment runtime context nor an API/Supabase key type", "The logging seam takes *slog.Logger, and only a failure no caller receives is logged above debug" and "Placeholder credentials in rendered examples name the real key type". |

Before changing code whose comment says what exposure it guards against, read that comment and keep the guard, or replace it with one that closes the same exposure.

Accepting a risk rather than closing it is a decision, so it should also trigger the `recording-decisions` skill.

Pinning and scanning what the repository executes is the `changing-build-and-continuous-integration` skill's territory.

Ephemeral local development artifacts, including scanner exports and write-ups of a vulnerability not yet fixed, stay out of the repository, or in the git-ignored `user.transient/` folder.

## Supabase Security Skills

Supabase's security team maintains shared, internal skills for security review and for threat modeling (at the time of writing this, they are not open source or otherwise public).

If they are available to you then use them: the review skills when writing or reviewing a change in the areas above, and threat modeling when a change adds a trust boundary, such as a new service, credential or persisted state.
