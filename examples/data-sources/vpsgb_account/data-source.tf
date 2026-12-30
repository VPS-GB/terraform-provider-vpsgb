# The account the token belongs to. Nothing personal is ever in state.
data "vpsgb_account" "me" {}

# Refuse to plan paid resources on an account that cannot order yet.
resource "terraform_data" "can_order" {
  lifecycle {
    precondition {
      condition     = data.vpsgb_account.me.can_order
      error_message = "This VPS GB account cannot order yet: ${coalesce(data.vpsgb_account.me.can_order_reason, "unknown")}."
    }
  }
}
