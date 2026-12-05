# Visual generation plans

`Build` freezes one task or a four/nine image batch from the provider's
owner/project-scoped SQL snapshot and current credential-free model selection.
It grants no file access, canvas reservation, approval or model execution permit.

Each child has its own UUID and immutable input revision. Explicit top-level
request fields remain distinct from defaults, canvas write fields are removed
from model arguments, and a supplied image seed increments exactly using integer
arithmetic for batch children. Null seeds remain unspecified. Single-task titles
are limited to requested references; batch bindings and editor provenance live
in local payloads rather than supplier parameters.

`MatchesSnapshot` compares all captured owner/project/editor/upstream facts while
ignoring only the random base input-revision ID allocated during a fresh read.
The business commit must resolve and recheck these facts in its own transaction.
Every getter and `PrivateJSON` returns independent data. Ordinary JSON/fmt does
not expose the private plan.

The native format has its own fingerprint and a bounded private storage record,
including editor provenance; it does not recompute or reinterpret historical
Source plan bytes/digests. `Executions` uses verified Core resource receipts and
the public adapter. The existing Core limit of 30 resources is explicit and never
implemented by truncating a reference set.

Ten vectors execute the actual Source `GenerationIntake.plan` method and real
Pydantic plan classes. Regenerate/check with
`scripts/export-go-generation-plans.py [--check]` in the pinned Source environment.
Related SQL tests preserve a `9007199254740993` output version through frozen
inputs, four child revisions and every local payload. These checks do not claim
task HTTP admission, paid dispatch, output publication or imported-task replay.
