# Monitoring for five hosts. The first month is invoiced when it is ordered and
# the monthly invoice starts a month later. Changing quantity or options shows
# the new monthly price in the plan and bills it from the next invoice.
resource "vpsgb_managed_service" "monitoring" {
  plan          = "monitoring"
  quantity      = 5
  options       = { telemetry = "logs" }
  company_name  = "Example Ltd"
  contact_name  = "Sam Example"
  contact_email = "ops@example.com"

  # Destroying this cancels it (once active): 30 days' notice, billing stops
  # at once. Leave it out and a destroy plan fails instead.
  on_destroy = "cancel"
}
