output "queue_ids" {
  description = "The queue of each team."
  value       = { for k, q in aws_connect_queue.team : k => q.queue_id }
}

output "routing_profile_arns" {
  description = "The routing profile of each team."
  value       = { for k, rp in aws_connect_routing_profile.team : k => rp.arn }
}

output "message_templates" {
  description = "The template of each team, with the version agents see."
  value = {
    for k, t in connectracer_qconnect_message_template.team : k => {
      id                    = t.message_template_id
      arn                   = t.arn
      active_version_number = t.active_version_number
      attachment_ids        = t.attachment_ids
    }
  }
}
