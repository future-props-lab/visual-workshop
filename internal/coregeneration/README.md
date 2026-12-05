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
