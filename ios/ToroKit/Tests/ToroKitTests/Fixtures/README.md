# OpenAPI example fixtures

`openapi-examples.json` holds the example payloads from the repo-root
`openapi.yaml`, keyed by operation. Keys are
`<operationId>_request[_<exampleName>]` and
`<operationId>_response<statusCode>[_<exampleName>]`, plus `health_up`
for the backend `GET /up` health check (not part of the OpenAPI doc).

Regenerate after editing `openapi.yaml`:

```sh
python3 ios/ToroKit/Tests/ToroKitTests/Fixtures/extract_openapi_examples.py
```

The extraction script walks every path/operation, collects request-body
and response `example`/`examples` values, and writes them sorted by key.
Tests decode each fixture into its DTO and assert the example's key
fields, so a contract change that breaks decoding fails here first.

`progression-cases.json` is not from OpenAPI: it is the shared
case table for the auto-progression rules (issue #37), read by
both the Go service tests (`backend/services/progression`) and
`ProgressionTests` here. Change a rule only by editing this file,
so both implementations move together.
