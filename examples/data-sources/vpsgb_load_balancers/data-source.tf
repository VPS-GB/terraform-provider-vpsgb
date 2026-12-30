data "vpsgb_load_balancers" "web" {
  status = "active"
  tags   = { env = "prod" }
}

output "web_load_balancer_ids" {
  value = [for lb in data.vpsgb_load_balancers.web.load_balancers : lb.id]
}
