# Unpaid invoices.
data "vpsgb_invoices" "owed" {
  status = "issued"
}

output "owed" {
  value = [for i in data.vpsgb_invoices.owed.invoices : "${i.number}: ${i.balance.amount} ${i.balance.currency}"]
}
