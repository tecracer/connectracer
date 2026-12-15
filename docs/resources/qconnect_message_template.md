---
page_title: "connectracer_qconnect_message_template Resource - connectracer"
subcategory: ""
description: |-
  Manages an Amazon Q in Connect (Wisdom) email message template in a MESSAGE_TEMPLATES knowledge base, including attachments. The template is shown to agents whose routing profile is listed in routing_profile_arns. Every change to content, language, default attributes or attachments is published as a new version and activated, so agents always see what Terraform applied.
  Template placeholders such as {{Attributes.Customer.FirstName}} pass through Terraform unchanged; only ${ and %{ are interpreted by Terraform.
---

# connectracer_qconnect_message_template (Resource)

Manages an Amazon Q in Connect (Wisdom) email message template in a `MESSAGE_TEMPLATES` knowledge base, including attachments. The template is shown to agents whose routing profile is listed in `routing_profile_arns`. Every change to content, language, default attributes or attachments is published as a new version and activated, so agents always see what Terraform applied.

Template placeholders such as `{{Attributes.Customer.FirstName}}` pass through Terraform unchanged; only `${` and `%{` are interpreted by Terraform.

## Example Usage

Two teams, each with a queue, a routing profile and an email template only its agents see.
The full example, with the HTML bodies and the attachment next to them, is in
[`examples/resources/content-message-templates`](https://github.com/tecracer/connectracer/tree/main/examples/resources/content-message-templates).

```terraform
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
```

<!-- schema generated by tfplugindocs -->
## Schema

### Required

- `channel_subtype` (String) The channel of the template. Only `EMAIL` is supported. Changing it replaces the template.
- `content` (Attributes) The content of the template. (see [below for nested schema](#nestedatt--content))
- `knowledge_base_id` (String) The ID of the `MESSAGE_TEMPLATES` knowledge base that holds the template. Changing it replaces the template.
- `name` (String) The name of the template, unique within the knowledge base.

### Optional

- `attachments` (Attributes Set) Local files attached to every email sent from the template. AWS never returns an attachment's content, so a changed file is only noticed through `source_hash`: set it to `filesha256(source)`. (see [below for nested schema](#nestedatt--attachments))
- `default_attributes` (Attributes) Default values for placeholders that have no value when the template is used. (see [below for nested schema](#nestedatt--default_attributes))
- `description` (String) The description of the template. Removing it from the configuration keeps the current description.
- `language` (String) The language of the template, for example `en_US` or `de_DE`. Removing it from the configuration keeps the current language.
- `routing_profile_arns` (Set of String) The ARNs of the Amazon Connect routing profiles whose agents see this template. Changing them does not create a new version.
- `tags` (Map of String) Tags for the template.

### Read-Only

- `active_version_number` (Number) The version agents currently see.
- `arn` (String) The ARN of the message template, without a version qualifier.
- `attachment_ids` (Map of String) The attachment IDs AWS assigned, keyed by attachment name.
- `attribute_types` (List of String) The attribute types the template's placeholders use, for example `AGENT` or `CUSTOMER_PROFILE`.
- `channel` (String) The channel AWS reports for the template.
- `content_sha256` (String) The checksum AWS computes over content, language, default attributes and attachments.
- `id` (String) The ID of this resource: `<knowledge_base_id>:<message_template_id>`.
- `knowledge_base_arn` (String) The ARN of the knowledge base.
- `latest_version_arn` (String) The ARN of the template's `$LATEST` version.
- `message_template_id` (String) The ID of the message template.

<a id="nestedatt--content"></a>
### Nested Schema for `content`

Required:

- `email` (Attributes) The content of an email template. (see [below for nested schema](#nestedatt--content--email))

<a id="nestedatt--content--email"></a>
### Nested Schema for `content.email`

Optional:

- `body` (Attributes) The body, as HTML, plain text or both. (see [below for nested schema](#nestedatt--content--email--body))
- `headers` (Attributes List) Additional email headers, at most 15. (see [below for nested schema](#nestedatt--content--email--headers))
- `subject` (String) The subject line.

<a id="nestedatt--content--email--body"></a>
### Nested Schema for `content.email.body`

Optional:

- `html` (String) The HTML body. Use `file()` or `templatefile()` to keep it next to the configuration.
- `plain_text` (String) The plain-text body.


<a id="nestedatt--content--email--headers"></a>
### Nested Schema for `content.email.headers`

Required:

- `name` (String) The header name.
- `value` (String) The header value.




<a id="nestedatt--attachments"></a>
### Nested Schema for `attachments`

Required:

- `name` (String) The file name recipients see, including its extension.
- `source` (String) The path of the local file, for example `"${path.module}/templates/a/terms.pdf"`.
- `source_hash` (String) The SHA-256 of the file, `filesha256(source)`. A new hash uploads the file again.


<a id="nestedatt--default_attributes"></a>
### Nested Schema for `default_attributes`

Optional:

- `agent_attributes` (Attributes) Defaults for `{{Attributes.Agent.*}}`. (see [below for nested schema](#nestedatt--default_attributes--agent_attributes))
- `custom_attributes` (Map of String) Defaults for `{{Attributes.Custom.*}}`.
- `customer_profile_attributes` (Map of String) Defaults for `{{Attributes.Customer.*}}`, keyed by the snake_case attribute name, for example `first_name`, `last_name`, `email_address` or `billing_postal_code`.

<a id="nestedatt--default_attributes--agent_attributes"></a>
### Nested Schema for `default_attributes.agent_attributes`

Optional:

- `first_name` (String) Default agent first name.
- `last_name` (String) Default agent last name.

## Import

Import is supported using the following syntax:

The [`terraform import` command](https://developer.hashicorp.com/terraform/cli/commands/import) can be used, for example:

```shell
# The import ID is knowledge_base_id:message_template_id.
# Attachments are imported by name only: the first apply uploads them again from `source`.
terraform import 'connectracer_qconnect_message_template.team["a"]' \
  "11111111-1111-4111-8111-111111111111:22222222-2222-4222-8222-222222222222"
```
