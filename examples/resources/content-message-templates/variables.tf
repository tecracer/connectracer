variable "region" {
  type        = string
  description = "The AWS Region of the Amazon Connect instance."
  default     = "eu-central-1"
}

variable "instance_id" {
  type        = string
  description = "The ID of the Amazon Connect instance."
}

variable "knowledge_base_id" {
  type        = string
  description = <<-EOT
    The ID of the instance's message-template knowledge base. Find it with:
    aws connect list-integration-associations --instance-id <instance_id> --integration-type Q_MESSAGE_TEMPLATES
    (the last part of IntegrationArn).
  EOT

  validation {
    condition     = can(regex("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$", var.knowledge_base_id))
    error_message = "knowledge_base_id must be the knowledge base UUID, not its ARN."
  }
}

variable "name_prefix" {
  type        = string
  description = "Prefix for the names of everything the example creates."
  default     = "tf-msg-tpl"
}

variable "language" {
  type        = string
  description = "The language of the templates."
  default     = "en_US"
}
