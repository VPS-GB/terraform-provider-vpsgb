data "vpsgb_web_site" "blog" {
  id = "VPSGB-WEB-7K2M9QX4"
}

output "upload_to" {
  value = "${data.vpsgb_web_site.blog.sftp.username}@${coalesce(data.vpsgb_web_site.blog.sftp.host, "ask support")}"
}

output "live_commit" {
  value = try(data.vpsgb_web_site.blog.git_deploy.live_commit, null)
}
