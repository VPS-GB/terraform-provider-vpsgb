# terraform-provider-vpsgb

The Terraform provider for [VPS GB](https://www.vpsgb.co.uk). It manages
servers, firewalls, load balancers, object storage, web hosting, certificates,
game servers and managed services through the VPS GB public API v1.

**Status: beta.** The provider is not on the Terraform
Registry yet. It will be published once the schema stops changing.
Until then you build it yourself and load it with `dev_overrides`. Attribute
names can still change between commits.

Every paid resource shows its price in `terraform plan`, and `terraform apply`
orders at exactly that price or not at all.

## Install (dev_overrides)

You need Go 1.25 or later and Terraform 1.14 or later. Ephemeral resources need
Terraform 1.10 and the `vpsgb_server_power` action needs 1.14.

```sh
git clone https://github.com/VPS-GB/terraform-provider-vpsgb
cd terraform-provider-vpsgb
make install                         # builds ./bin and writes ./dev.tfrc
export TF_CLI_CONFIG_FILE=$PWD/dev.tfrc
```

`dev.tfrc` points `vps-gb/vpsgb` at the binary in `./bin`:

```hcl
provider_installation {
  dev_overrides {
    "vps-gb/vpsgb" = "/path/to/terraform-provider-vpsgb/bin"
  }
  direct {}
}
```

With a dev override you do not run `terraform init` for this provider.
Terraform prints a warning that overrides are active. That is expected.

## Configure

```hcl
terraform {
  required_providers {
    vpsgb = {
      source = "vps-gb/vpsgb"
    }
  }
}

provider "vpsgb" {}
```

| Setting | Environment | Default |
|---|---|---|
| `token` | `VPSGB_TOKEN` | none. Without a token, only the public catalogue data sources work. |
| `endpoint` | `VPSGB_ENDPOINT` | `https://www.vpsgb.co.uk/api/v1` |
| `poll_interval` | | `5s`. How often to poll while a resource settles. |

To create a token, open **API tokens** (`/api-tokens`) in the dashboard. Every
token expires (7 days by default) and is limited to the scopes you give it.
Keep the token in the environment, not in `.tf` files. A token can only see
and change its own account.

## Example

The cheapest plan that fits, a server whose price shows in the plan, a wait
for it to come up, and the account firewall:

```hcl
# The cheapest ARM plan with at least 2 vCPUs and 4 GB that can be ordered today.
data "vpsgb_server_plan" "app" {
  min_vcpu       = 2
  min_memory_mb  = 4096
  architecture   = "aarch64"
  orderable_only = true
  cheapest       = true
}

# `terraform plan` shows price.due_now and price.recurring (from POST /quotes).
# The apply sends that price back as its acceptance: if the price has changed
# since the plan, the order is refused, not placed at the new price.
resource "vpsgb_server" "app" {
  name             = "app-1"
  plan             = data.vpsgb_server_plan.app.code
  image            = "debian-12"
  ssh_public_key   = file("~/.ssh/id_ed25519.pub")
  client_reference = "app-1" # finds the order again if an apply loses the API's answer
  tags             = { env = "prod" }

  # If the price depends on another resource, it cannot be shown at plan time.
  # Set max_monthly_price and the order goes through only at or below it.
  # max_monthly_price = "15.00"
}

# The apply returns once the order is accepted. This waits until the server
# is running. That can take in payment and review.
resource "vpsgb_order_ready" "app" {
  id      = vpsgb_server.app.id
  timeout = "2h"
}

# The account firewall covers every server on the account. It is
# authoritative: these are all of your own rules.
resource "vpsgb_firewall" "account" {
  default_rules = true # SSH and ping from your own network and from VPS GB's

  rule {
    protocol    = "tcp"
    port        = "443"
    sources     = ["198.51.100.0/24", "203.0.113.0/24"]
    description = "partners"
  }

  rule {
    protocol    = "tcp"
    port        = "22"
    sources     = ["192.0.2.0/24"]
    description = "office"
  }
}

output "app_ipv4" {
  value = vpsgb_server.app.ipv4
}
```

Sources are IPv4 CIDRs in canonical form, and none may overlap VPS GB's
management network. That is why the API refuses `0.0.0.0/0` for now, even on a
server with a public address: open a port to the whole internet in the control
panel instead.

If the account firewall already has rules that your configuration does not
list, the first apply stops and lists them. Add them as `rule` blocks, run
`terraform import vpsgb_firewall.account account`, or set
`replace_existing_rules = true`.

There is an example for every resource, data source, ephemeral resource and
action under [`examples/`](examples/). The reference documentation in
[`docs/`](docs/) is generated from the schemas and those examples
(`make generate`).

## Money and destroy rules

These rules apply to every order-backed (paid) resource: `vpsgb_server`,
`vpsgb_load_balancer`, `vpsgb_public_ip`, `vpsgb_bastion`,
`vpsgb_object_storage`, `vpsgb_certificate`, `vpsgb_game_server` and
`vpsgb_managed_service`.

- **The plan shows the price.** `price` is computed at plan time. The apply
  accepts exactly that price, with an idempotency key, so a retried apply
  never orders twice.
- **Nothing is replaced.** Changing an input that is fixed once ordered (plan,
  image, region, ...) is an error at plan time. It never destroys the order
  and creates a new one.
- **Destroy does not cancel unless you say so.** A plan that would destroy a
  paid resource fails by default, because deleting something that holds your
  data and stopping its billing should never be a side effect. To cancel it,
  set `on_destroy = "cancel"`, apply, and then destroy it. It is cancelled
  under its own terms (most products give 7 days' notice, a managed service
  30; a live public address or Bastion goes at once), and leaves state once
  billing has stopped. Replacing one (`-replace`, or a tainted resource) needs
  the same setting.
- **Certificates cannot be cancelled through Terraform.** Contact support.
- **To stop managing something without cancelling it**, use a `removed` block:

  ```hcl
  removed {
    from = vpsgb_server.app
    lifecycle { destroy = false }
  }
  ```

- **A billing change is priced too.** For a managed service, a change to
  `quantity` or `options` changes the bill in place. The plan shows the new
  price and the apply accepts exactly that price.
- **The order references are the ids.** `vpsgb_order_ready`,
  `terraform import` and the data sources all take references like
  `VPSGB-VPS-AB12CD34`.

The free resources (`vpsgb_firewall`, `vpsgb_server_firewall`,
`vpsgb_ssh_key`, `vpsgb_snapshot`, `vpsgb_resource_tags`,
`vpsgb_object_storage_access_key`, `vpsgb_web_site_sftp_address`) are created,
changed and destroyed normally. `vpsgb_public_ip_reverse_dns` is free too, but
the API cannot clear a PTR record, so destroying it leaves the record as it is.

Secrets returned at create time are kept in state, which is how Terraform
works: an object storage access key's secret, for example, is shown only once.
Short-lived credentials (`vpsgb_token`, `vpsgb_web_site_credentials`,
`vpsgb_managed_service_credentials`) are ephemeral resources and are never
written to state.

## Developing

See [DEVELOPING.md](DEVELOPING.md) for the layout, conventions and the rules
for paid resources. In short:

```sh
make test       # unit tests against a fake API
make testacc    # acceptance tests: TF_ACC=1, VPSGB_ENDPOINT and VPSGB_TOKEN
make generate   # terraform fmt the examples, regenerate docs/
```

Run the acceptance tests against a test instance of the API, never against
production. The tests
refuse an endpoint on vpsgb.co.uk unless `VPSGB_ACC_ALLOW_PRODUCTION=1` is set.

## Licence

[Mozilla Public License 2.0](LICENSE).
