# Visual to Core execution adapter

`PrepareExecution` translates an already normalized, resolved task plan into the
public Core `protocol.Execution`. It performs no IO and creates no authority.
A caller must first use `generationinput` and the owner's current SQL snapshot;
the adapter must not receive an unvalidated HTTP body as a plan.

Like Source `core_models.prepare`, only the original explicit top-level fields
become provider parameters. Null model fields are omitted, typed workflow nulls
are omitted without rewriting arbitrary dynamic JSON, and local asset IDs are
replaced by verified Core resource receipts. The complete resource set is kept
even when a parameter was omitted. The same app or Core must own every receipt;
additional or missing receipts are rejected.

The planner removes canvas-write fields after resolving them. Revalidating that
intermediate payload with the original request's cross-field validator would
incorrectly reject Source canvas reference plans, so this adapter reads the
trusted normalized plan instead. Core still validates its execution at admission.

215 vectors execute the actual maintained Source preparation loop extracted by
AST, using the pinned Source Python/Pydantic versions and synthetic in-memory
facts. Regenerate/check with `scripts/export-go-core-generation.py [--check]`.
No endpoint, credential, network request, paid task, dispatch permit, resource
upload or business mutation is supplied by this package.

## Scoped original uploads

`Uploads` is a separate IO component; `PrepareExecution` remains pure. It uses
only public chunk upload/status/finish and resource-find SDK methods, has no
Submit method, and never starts a paid generation. `ValidateUploadSet` rejects
more than 30 references, preserving the current public Core execution limit.
Each original is at most the Source limit of 256 MiB and uses 1 MiB chunks.

The provider supplies `UploadOriginals.Open/Check`. These must prove the owner,
CURRENT project membership or current linked ordinary-library membership and
exact revision; historical pins are not permission. A generic `Asset.ProjectID`
check would incorrectly reject linked originals and is deliberately absent.
The component checks the returned scoped facts, an anchored regular FD, full
SHA256/length, and FD identity/mode/size/mtime/ctime before and after upload. It
uses ReaderAt and does not move the original's file offset. No original path is
stored in the journal or returned to a browser.

`UploadJournal` belongs to the Visual business DB. Its stable attempt key includes owner,
asset, revision, complete SHA, application, project and the complete original
browser JobAuthorization. Its payload additionally freezes original filename/MIME/size
and the original browser JobAuthorization
(without credentials). `Admit` returns created only after known successful
COMMIT. `CompareAndSwap` must compare the complete previous record and sequence,
write the next record in one transaction, require exactly one affected row, and
report an uncertain COMMIT as an error. Unknown/imported schemas must fail closed;
Read must not initialize a missing store or mint rights. All DTOs need detached
copies. No SQL adapter, source migration or second task queue is provided here.

`Prepare` mints a nonserializable process-local `UploadPermit` only from a newly
committed prepared admission. Copies share a mutex. `UploadNew` writes a durable
begin/append/finish fence before network IO. It never repeats an uncertain Begin
or an uncertain append at the same offset. A live permit may query the exact
pending end offset before continuing a later, not-yet-issued chunk. Repeating
Prepare or reading a persisted record cannot recreate this permission. Changing
project or original browser identity creates an independent authorized attempt;
it cannot inherit old phase/offset/permit. Before Begin, an exact read-only
FindResource can reuse already confirmed content under the current scope.

`Observe` never begins uploads or appends bytes. It can query an existing upload,
find its exact complete resource, or Finish an existing upload positively known
to have all bytes. Partial or missing receipts stay unconfirmed. It preserves
complete receipts privately even on late revocation, but returns no resource to
a revoked session. Authorization is refreshed around every Core RPC and before
exposing a result. Original browser bindings remain compatible. New callers can
instead supply canonical `BackgroundAuthorization` from the public Host capture
API and its `BackgroundJobs` port: the original browser or local writable plugin
pairing is refreshed as its actual actor, without substituting a browser token.
The private binding contains no credential; dual or noncanonical bindings fail.

An optional `AttemptID` binds uploads to an explicitly new preparation plan.
Unknown earlier uploads retain their fences and receipts; a new plan can prepare
independently and reuse only exact confirmed content through a fresh scoped read.
It cannot recover a previous upload permit or authorize paid task submission.
Omitting these new fields preserves the original journal key and serialized input.

The normal tests use actual loopback HTTP and the public SDK against a synthetic
protocol fixture. `uploads_native_test.go` additionally supports an explicit
`nativecoreproof` build tag and private `FPL_UPLOAD_NATIVE_PROOF` config to test
an actual provider-CLI Core binary, ordinary-user SSO exchange, multi-chunk upload,
read-only recovery, complete download SHA and revoked-session denial. The journal
and scoped original ports in that test are synthetic; it does not claim Visual
SQL/HTTP integration, paid execution, or formal installation.

The SQL adapter can call `ValidateUploadRecord` and
`ValidateUploadTransition(before, after)` to share the exact understood phases,
immutable input binding, sequence increment, fixed upload identity and confirmed
pending-end rules. These pure validators confer no authority and cannot mint a
permit or convert an imported/unknown attempt into executable work.
