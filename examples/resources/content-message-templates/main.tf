# Two teams, each with its own queue and routing profile, and an email message
# template per team: agents in routing profile A see template A, agents in
# routing profile B see template B.
#
#   hours of operation (24/7)
#     ├─ queue A ──▶ routing profile A ◀── message template A (+ attachment)
#     └─ queue B ──▶ routing profile B ◀── message template B
#
# Preconditions: an Amazon Connect instance and the ID of its message-template
# knowledge base (Q_MESSAGE_TEMPLATES integration). Nothing else.

terraform {
  required_version = ">= 1.5"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = ">= 6.0"
    }
    connectracer = {
      source  = "tecracer/connectracer"
      version = ">= 0.11.0"
    }
  }
}

provider "aws" {
  region = var.region
}

provider "connectracer" {
  region = var.region
}

locals {
  teams = {
    a = {
      display_name = "Team A"
      subject      = "Your enquiry with Team A [{{Attributes.Case.case_id}}]"
      attachments  = ["terms.pdf"]
    }
    b = {
      display_name = "Team B"
      subject      = "Your enquiry with Team B [{{Attributes.Case.case_id}}]"
      attachments  = []
    }
  }
}

resource "aws_connect_hours_of_operation" "always_open" {
  instance_id = var.instance_id
  name        = "${var.name_prefix}-always-open"
  description = "Open around the clock, for the message template example"
  time_zone   = "Europe/Berlin"

  dynamic "config" {
    for_each = ["MONDAY", "TUESDAY", "WEDNESDAY", "THURSDAY", "FRIDAY", "SATURDAY", "SUNDAY"]
    content {
      day = config.value
      start_time {
        hours   = 0
        minutes = 0
      }
      end_time {
        hours   = 23
        minutes = 59
      }
    }
  }
}

resource "aws_connect_queue" "team" {
  for_each = local.teams

  instance_id           = var.instance_id
  name                  = "${var.name_prefix}-${each.key}"
  description           = "${each.value.display_name} queue"
  hours_of_operation_id = aws_connect_hours_of_operation.always_open.hours_of_operation_id
}

resource "aws_connect_routing_profile" "team" {
  for_each = local.teams

  instance_id               = var.instance_id
  name                      = "${var.name_prefix}-${each.key}"
  description               = "${each.value.display_name}: handles queue ${each.key} and sees template ${each.key}"
  default_outbound_queue_id = aws_connect_queue.team[each.key].queue_id

  media_concurrencies {
    channel     = "VOICE"
    concurrency = 1
  }
  media_concurrencies {
    channel     = "EMAIL"
    concurrency = 1
  }

  queue_configs {
    channel  = "VOICE"
    delay    = 0
    priority = 1
    queue_id = aws_connect_queue.team[each.key].queue_id
  }
  queue_configs {
    channel  = "EMAIL"
    delay    = 0
    priority = 1
    queue_id = aws_connect_queue.team[each.key].queue_id
  }
}

resource "connectracer_qconnect_message_template" "team" {
  for_each = local.teams

  knowledge_base_id = var.knowledge_base_id
  name              = "${var.name_prefix} - ${each.value.display_name}"
  description       = "Email template for ${each.value.display_name}"
  channel_subtype   = "EMAIL"
  language          = var.language

  content = {
    email = {
      subject = each.value.subject
      body = {
        html = file("${path.module}/templates/team-${each.key}/body.html")
      }
    }
  }

  # The template is shown to agents of this team's routing profile only.
  routing_profile_arns = [aws_connect_routing_profile.team[each.key].arn]

  default_attributes = {
    agent_attributes = {
      first_name = "Your"
      last_name  = "${each.value.display_name}"
    }
    customer_profile_attributes = {
      first_name = "Customer"
    }
  }

  # Attachments live next to the template's body.html.
  attachments = [
    for file_name in each.value.attachments : {
      name        = file_name
      source      = "${path.module}/templates/team-${each.key}/${file_name}"
      source_hash = filesha256("${path.module}/templates/team-${each.key}/${file_name}")
    }
  ]

  tags = {
    Example = "content-message-templates"
  }
}
