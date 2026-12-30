# Extra rules for one server, on top of the account firewall's (they add up;
# there is no deny rule). Create waits for the server to be built.
resource "vpsgb_server_firewall" "db" {
  server_id = "VPSGB-VPS-7KQ2M9XA"

  rule {
    protocol    = "tcp"
    port        = "5432"
    sources     = ["10.128.7.0/24"]
    description = "postgres from my network"
  }
}
