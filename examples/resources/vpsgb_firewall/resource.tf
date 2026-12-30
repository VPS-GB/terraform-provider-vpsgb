# The account firewall: every server on the account. Authoritative -- these
# are all of your own rules. Destroying it puts the defaults back.
resource "vpsgb_firewall" "account" {
  default_rules = true # SSH and ping from your own network and VPS GB's

  rule {
    protocol    = "tcp"
    port        = "22"
    sources     = ["192.0.2.0/24"]
    description = "office"
  }

  rule {
    protocol = "tcp"
    port     = "8000-8100"
    sources  = ["198.51.100.0/24", "203.0.113.0/24"]
  }

  rule {
    protocol = "icmp" # no port
    sources  = ["203.0.113.0/24"]
  }
}
