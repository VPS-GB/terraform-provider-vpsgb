# Tag a service bought on the website (or managed elsewhere) without owning it here.

resource "vpsgb_resource_tags" "web" {
  resource_id = "VPSGB-VPS-7KQ2M9XA"
  group       = "production"
  tags = {
    env  = "prod"
    team = "web"
  }
}
