# Generation options

`GET /v1/visual-workshop/generation-options` keeps the existing Visual response
shape `{models: [...]}`. The authenticated application session is passed to the
public Core SDK; Visual reads no Core database and owns no provider templates.
Only the existing public DTO fields are projected. The response is withheld if
the session is revoked while the catalog is being read.

This route declares parameters for native image/video models currently supported
by Core. It creates no task, reserves no canvas revision and grants no reference
or paid execution authority. Generation submission is a separate use case.
