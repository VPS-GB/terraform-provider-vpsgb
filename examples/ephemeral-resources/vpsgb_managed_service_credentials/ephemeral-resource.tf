# Terraform 1.10 or later; the token needs managed_services:read and
# managed_services:credentials. Read on every plan and apply, never kept in
# plan or state.
ephemeral "vpsgb_managed_service_credentials" "monitoring" {
  managed_service_id = "VPSGB-MS-ABCD2345"
}

# E.g. hand the ingest login to an agent's config through a write-only
# argument (Terraform 1.11+), or to a provider block:
#   remote_write url  = "${ephemeral.vpsgb_managed_service_credentials.monitoring.endpoint}/api/v1/push"
#   basic_auth        = username / password
