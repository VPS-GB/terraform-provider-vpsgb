# Terraform 1.10 or later; the token needs web:credentials (never part of
# Full access). Read on every plan and apply, never kept in plan or state.
ephemeral "vpsgb_web_site_credentials" "blog" {
  web_site_id = "VPSGB-WEB-7K2M9QX4"
}

# E.g. manage the site's database with a MySQL provider:
provider "mysql" {
  endpoint = "db.example.vpsgb.co.uk:3306"
  username = ephemeral.vpsgb_web_site_credentials.blog.database_username
  password = ephemeral.vpsgb_web_site_credentials.blog.database_password
}
