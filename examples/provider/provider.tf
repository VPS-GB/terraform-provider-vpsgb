terraform {
  required_providers {
    vpsgb = {
      source = "vps-gb/vpsgb"
    }
  }
}

# The token comes from VPSGB_TOKEN when not set here. Create one at
# https://www.vpsgb.co.uk/api-tokens - tokens always expire (7 days by default).
provider "vpsgb" {}
