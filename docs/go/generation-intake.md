# Native generation intake transaction

This component admits local Visual tasks; it does not submit a model, download
results, replace the provider driver or activate imported business data.
`generationrun` supplies the authenticated original actor, frozen originals and
current authorization; the HTTP/controller boundary never accepts plans,
resources or retention capabilities as user authority.

`generation.StoredIntake` stores the immutable native plan, original private actor
metadata, frozen batch and stable caller request ID. The native private table
shares Visual's existing service ledger and DB with the original task/batch/
decision/dispatch tables. Common `dispatch.Migrations()` are appended unchanged.
Explicit init/stopped upgrade applies them; Open/Attach only checks them. Source
SQL/checksums are unchanged. New decision `source_path`/`source_assertion` contain
an inert native-format marker, not a Source assertion/JWT or a credential. Older
Source decisions lack the native association and cannot create execution rights.

`Start` compares a stable fingerprint of owner/project, the original normalized
request plus original field sets and frozen batch. A repeat returns the original
plan/model/actor, even when a newly read plan allocated different random IDs.
Different input under the same request ID conflicts. Fresh authorization runs
before the transaction and after its known COMMIT. Only a new known COMMIT whose
final authorization passed installs a private process-local Start gate. A reader,
reopened repository, failed/unknown COMMIT or old preparing row cannot recreate it.

`PrepareRetention` requires that live gate before new Assets preparation. It
prepares a per-plan `generation-input` pinset: resource ID=plan ID, scope ID=project,
expected=-1, all references described, no inherited/carried read permission. Even
an empty set is prepared and committed. Prepared metadata must exactly match
`Plan.Originals` revision/name/MIME/bytes. The owning `fresh` callback also checks
complete frozen original SHA/current membership before final admission.

`Commit` verifies the private plan/batch, exact Core resource metadata/full SHA,
and the opaque retention capability bound to this repository. It consumes its
live Start gate once, then calls `dispatch.AdmitManyOwned`. Its one business SQL
callback re-resolves the original input with the same selected reference rules,
compares the full snapshot fingerprint, checks reserved canvas/design scope, and
atomically writes all1/4/9 business tasks, batch, task-to-node bindings, local Core
dispatches, decision=active and `References.Record(...,0,false)`. Every write must
affect exactly one row. Provider calls, hashing and Assets preparation stay
outside that SQL transaction. Root's pure canvas attachment owns layout semantics.

Only a known fresh COMMIT returns the original opaque dispatch permits. Replays
of an active admission are read-only and return no permits. Known rollback clears
uncommitted result/record projections and aborts only the prepared retention
attempt; unknown COMMIT keeps its records and hold evidence without permissions.
After a known COMMIT, retention delivery is an outbox step. A delivery/late-auth
error preserves the committed records but returns no permit. `ResumePending`
can deliver that local outbox; it must never mint a lost execution permission.

`CommitPrepared` wraps retention preparation then the checked transaction, keeping
these stages separate. `Observe` reads only the original owner-scoped active
public task/batch DTO and existing Core dispatch association, without reopening
originals or doing preparation. Preparing/aborted decisions remain explicit
unconfirmed/aborted errors. `AbortPreparing` cannot undo an active or existing
common dispatch. `MarshalJSON` refuses private intake/admission/retention objects.

Synthetic SQLite/race checks cover stable-request/model/actor/batch binding,
1/4/9 SQL atomicity, concurrent Start/Commit, RAISE IGNORE and actor-rewrite
triggers, deferred-FK unknown COMMIT, late authorization, original metadata/SHA,
current link removal versus historical pins, delivery failure/outbox recovery,
reopened repositories without live gates and16MiB private-plan bounds. No model
or formal service installation is part of this component's acceptance.
