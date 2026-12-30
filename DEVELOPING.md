# Developing terraform-provider-vpsgb

The contract this provider speaks is the VPS GB public API v1, described by
`GET /api/v1/openapi.json`. When the API and this file disagree, the API wins
and this file is wrong.

## Build and run offline

```sh
make install                      # builds ./bin and writes dev.tfrc
export TF_CLI_CONFIG_FILE=$PWD/dev.tfrc
cd examples/... && terraform plan # no `terraform init` needed for this provider
```

There is no registry release yet. `source = "vps-gb/vpsgb"` resolves through
`dev_overrides` only.

## Layout and conventions

- `internal/client/<area>.go` — typed methods and structs for one API area.
  Structs use the API's field names (`json:"..."`); money is
  `client.Money{Amount string, Currency string, Period *string}`; times are
  `time.Time` / `*time.Time`; optional fields are pointers. No business logic.
- `internal/provider/data_<name>.go`, `resource_<name>.go`, `ephemeral_<name>.go`,
  `action_<name>.go` — one Terraform type per file, registered in an `init()`
  with `registerDataSource` / `registerResource` / ... **Never edit a shared
  list.** `data_regions.go` is the reference shape for a data source.
- Descriptions are plain `Description` strings that say what a value is and,
  for read-only data, why.
- Attribute names are the API's field names. Money attributes are objects
  `{amount, currency, period}` with string amounts.
- Errors always go through `addAPIError`, which attaches JSON-Pointer field
  errors to the attribute they name.
- Enums the API returns (status, state, health) are **open**: never validate
  them in the provider; pass unknown values through.

## Rules for order-backed (paid) resources

These protect the customer's money and data and are not optional:

1. No `RequiresReplace` on an input of a paid resource. Changing an immutable
   input is a plan-time error via `refuseImmutableChanges` (common.go).
2. Destroy plans are refused unless `on_destroy = "cancel"` and the API says
   `cancellation.self_service` (or it is already cancelling). Delete checks
   again from a fresh read: a replacement reaches Delete without any destroy
   plan having been seen.
3. `price` is computed in `ModifyPlan` from `POST /quotes` on create only;
   Create sends it back as `accept`, with an `Idempotency-Key`.
4. Create returns at order acceptance; Read never removes an order-backed
   resource from state except on 404.
5. Validators mirror the API's own rules so normalisation never shows as a
   diff (the API rejects rather than rewrites).
6. An input that changes the bill IN PLACE (a managed service's quantity and
   options: `updatable`) is re-priced in `ModifyPlan` (`changePlan`: POST
   /quotes with the resource's id) and the update accepts exactly that price
   (PATCH with `accept` and an `Idempotency-Key`). A change the ledger has not
   taken yet reads back as what it is becoming (`pending_change`), so it is
   never asked for twice.
7. A product that can be cancelled is `cancellable`. The default is
   `actions/cancel` confirmed with the order's id; one that ends another way
   (a public address, a Bastion) has its own `cancel` func. Delete leaves
   state only once billing is confirmed stopped or the API has accepted the
   cancellation; a 202 that changed nothing is an error.
8. A one-off (`oneOff`: a certificate) has `price.recurring` and
   `price.period` null, and `accept` sends them as null.

## Rules for credentials (secrets)

1. A secret the API can show again (a website's or managed service's
   password) is an **ephemeral resource**: read on Open, never in the plan or
   state. One the API shows ONCE (a child token, an S3 secret) is either an
   ephemeral resource that is created on Open and revoked on Close
   (`vpsgb_token`), or a free resource that keeps the create response's secret
   in state, `Sensitive`, and never reads it again (`vpsgb_object_storage_access_key`).
2. Ephemeral resources are opened on EVERY plan and apply, so Open must be
   harmless to repeat. That is why server rescue and reset-access are not in
   this provider at all: an ephemeral resource would reboot the server on
   every plan, and an action cannot return the password.
3. A secret-bearing create sends an Idempotency-Key, so the client may retry
   it; a retry that meets 409 secret_not_replayable (`client.SecretNotReplayable`)
   means the first attempt made the thing and its secret is gone. Revoke what
   it made when details.resource_ref names it; otherwise say so plainly.
4. Never log, print or put in an error message a secret value, in tests too.

## Tests

- **Unit** (`go test ./...`): `resource.UnitTest` against `fakeAPI` in
  `provider_test.go` — canned JSON in exactly the shapes the API returns.
  Unknown routes fail the test. These need the Terraform CLI
  (`TF_ACC_TERRAFORM_PATH` or `terraform` on PATH).
- **Acceptance** (`TF_ACC=1 make testacc`): against a
  test instance of the API. Set `VPSGB_ENDPOINT`, `VPSGB_TOKEN` and, for paid
  orders, `VPSGB_ACC_SETTLE` (a PHP script that pays an order by its client
  reference; those tests are skipped without it). `testAccPreCheck` refuses to
  run against production.
- Assertions: `ConfigStateChecks` with `statecheck`/`knownvalue`, not the
  legacy `Check` functions.
