# The cheapest ARM plan with at least 2 vCPUs and 4 GB that can be ordered today.
data "vpsgb_server_plan" "app" {
  min_vcpu       = 2
  min_memory_mb  = 4096
  architecture   = "aarch64"
  orderable_only = true
  cheapest       = true
}

output "plan" {
  value = "${data.vpsgb_server_plan.app.code}: ${data.vpsgb_server_plan.app.price.amount} GBP/month"
}
