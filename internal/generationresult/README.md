# Confirmed generation originals

This provider-owned leaf materializes one confirmed public Core resource. It
never submits/resumes a model, selects another task's result, updates a Canvas,
or exposes a private path. Source ownership is
`python/fpl_visual/workshop/generation/generation_output.py`, `workshop/uploads.py`
and `media/visual/visual_upload_stages.py`. Existing Source migrations and legacy
Visual upload stages are unchanged.

The business adapter must first run `generation.CheckTaskReceipt` against the
complete original dispatch/Core task and freeze the generated filename
(`<model-slug-basename>-<Visual-child-first-8><resource-suffix>`). It passes
`Request` with the owner/project/Visual child/Core task, exact public resource,
generation kind, filename, whole confirmed Outcome, and SHA256 of
`json.Marshal(task.Outcome)`. This leaf independently checks that Outcome SHA,
completed acknowledgement and unique exact `resources` descriptor. Multiple
outputs are rejected explicitly; it does not silently choose the first.
Default display names follow Source's extension removal; original names and
bytes remain unchanged. The descriptor fingerprint retains every Source
VisualUpload field, including the generated child and nullable composition ID;
the separately versioned native fingerprint binds the complete request/Outcome.

Wire `Materializer` with `NewGenerationResultFiles(ctx, assetsDB)` (storage),
`AssetOriginals{Store: files}`, the public Core SDK and an existing private
staging root. Call `Materialize(ctx, subject.Token, request, fresh)` using the
explicit runtime Subject; never capture an HTTP request or substitute the
application service credential for its user token. `fresh` must check the same
original actor, active project/task/cancellation and immutable job evidence.
The manager supplies its owned background context. Fresh checks and all
potentially expensive external/file I/O happen outside SQL transactions.

The Assets adapter uses only a distinct UUID5 namespace inside the existing
Go-owned `asset_upload_receipts` table. Ordinary `UploadLibrary` keys/results
are untouched. A format/version marker, full request fingerprint and exact
private original row are retained. The receipt ID binds owner + Visual child;
changing its Core task, project, Outcome or resource conflicts rather than
creating another writer. `writing` is committed before download and only a
known newly committed Claim can perform I/O. Existing `writing`/`staged` rows
are observation-only pending facts, including imported rows and lost COMMIT
acknowledgements. Reading a receipt cannot reconstruct a physical-write permit.

The public SDK streams bounded 1MiB chunks and verifies every resource receipt
and complete SHA. Kit held directory FDs own the disposable private download and
cleanup; a linked/swapped ancestor cannot redirect them. The local FD is fully
hashed/version-checked again. Core `Assets.PrepareOriginal` exclusively owns the
new random asset/storage key, original format checks, anchored final copy and
rollback deletion; this leaf does not copy Core's physical publication code.
The current public SDK bounds a resource to 256MiB. Image/video/audio use the
same original-format port and exact expected kind; this batch's full positive
HTTP evidence is a real nonempty PNG. Video GIF-to-inspection conversion and
multi-resource outputs are not claimed complete.

After a staged private record, a fresh check precedes the short publication
transaction. The Assets row and `published` receipt are committed together;
every write requires one affected row and an exact readback to reject SQL
IGNORE/rewrites. A project Canvas projection must still be owned, present,
nondeleted and free of an unrelated pending reference mutation. Only positively
known rollback discards this invocation's prepared lease. Unknown stage/COMMIT
keeps originals and evidence; it never retries the model or stages another file.
Old incomplete attempts require explicit provider reconciliation, not automatic
startup replay. A confirmed published receipt is read-only reusable after full
current metadata, FD version and SHA verification.

`Published` contains the internal Assets row and stable receipt ID. It must not
be serialized as an HTTP DTO. A nonzero published value with an error is a known
local publication followed by incomplete custody/fresh verification: retain the
fact, do not report it as an absent file or return data to a revoked actor.
Requests, private records and published values deliberately reject default JSON
serialization; private persistence uses explicit methods.

The business adapter separately commits Source `pending_asset_id`,
`pending_receipt_id`, `remote_output_sha256`, task/output/history and Canvas
under its own transaction, delivers the reference outbox, then completes the
task. Assets and Visual DBs are not one atomic transaction. A later Canvas CAS
or reference-delivery failure retains this original receipt for reconciliation;
it never justifies another model execution or deletion of an uncertain original.

Relevant race tests cover actual local HTTP/public SDK multi-chunk bytes, real
Assets/receipt SQL, SHA/read-only replay, truncated responses, late revocation,
lost stage/publication acknowledgements, SQL IGNORE/rewrites, binding conflicts
and eight concurrent callers sharing one physical writer. They use synthetic
data and no models. This leaf alone does not certify an installed application
or the final business/controller integration.
