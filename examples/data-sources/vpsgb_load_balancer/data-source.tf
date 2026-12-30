data "vpsgb_load_balancer" "front" {
  id = "VPSGB-LBR-7K2M9QX4"
}

output "front_ready" {
  value = data.vpsgb_load_balancer.front.state == "ready" && data.vpsgb_load_balancer.front.health == "healthy"
}
