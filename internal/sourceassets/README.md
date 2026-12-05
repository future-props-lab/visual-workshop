# Explicit imported-original resolver

This leaf implements `assets.ImportedOriginals` only for explicit storage
version 3. It never searches for a missing version 1/2 file, opens a historical
path, reads a sibling database, or turns an application credential into a user
session. Root assembly supplies:

- `SourceBindings.LookupSourceOriginal(ctx, owner, assetID)`: a verified immutable
  schema-1 import binding. `Locator` is `source-` plus the full source fingerprint
  and must equal `Asset.StorageKey`; it is an identifier, not a filesystem path.
- `CoreOriginals`: Core's public `SourceOriginal`/`CopySourceOriginal` SDK methods.
- `SubjectProvider`: trusted current account, verified historical owner mapping,
  fixed application, original browser/plugin session and fresh authorization.
- an already initialized private `CacheRoot` and explicit positive `MaxBytes`.

Binding owner/id/application, filename, media kind, MIME, length, original SHA
and source fingerprint are immutable. Display name, metadata revision, folder
and project organization are not physical original versions. The owning generic
Assets store remains responsible for rereading its current row after resolution.

Every open checks fresh authority, the binding and the actual Core metadata.
Cache keys partition application/account/historical owner/asset and the entire
binding without putting tokens or raw locators in paths. Existing bytes are
opened with rooted NOFOLLOW, checked for private regular-file mode, exact size,
complete SHA and FD version including ctime, then reauthorized against binding
and Core metadata before returning the owned FD at offset zero. A new session
can reuse verified bytes only after its own fresh Core gate; revoked or changed
descriptions cannot inherit an earlier cached read.

Cache misses stream the limited SDK copy into Kit's private EXCL preparation,
verify full size/SHA independently, wait for the SDK's final metadata check,
then check authorization and binding again before atomic publication. A prior
file is never replaced: a verified concurrent winner is reused; a corrupt,
unsafe or unconfirmed prior is retained and the call fails. Known per-call
incoming files are cleaned only by Kit's owned preparation helper. The cache is
reconstructible storage, not an original ledger or execution authority.

Tests use the actual private filesystem and an explicitly simulated SDK, with
no real user/source originals or model calls. They cover >1MiB full bytes,
eight concurrent opens, no-replace winners, scope and immutable descriptor
rejection, interrupted/unknown/wrong-SHA copies, late revoke/binding changes,
cache corruption/links/permissions, restored-mtime rewrites, session changes,
gate rejection, cancellation and missing dependencies/root initialization.
Actual custody HTTP/SDK proof belongs to Core's `source_original` tests. Real
binding tables, actual source-root activation and the application's HTTP
composition are not asserted by these leaf tests.
