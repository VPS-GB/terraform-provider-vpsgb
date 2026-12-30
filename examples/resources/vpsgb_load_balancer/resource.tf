# The first month is invoiced when it is ordered; it is built once paid.
resource "vpsgb_load_balancer" "front" {
  name = "front-door"
  plan = "lb-standard"
}
