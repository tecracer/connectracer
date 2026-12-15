# Email message templates per routing profile

This example builds, on a plain Amazon Connect instance:

| What | How many | Resource |
|---|---|---|
| Hours of operation, open 24/7 | 1 | `aws_connect_hours_of_operation` |
| Queues, one per team | 2 | `aws_connect_queue` |
| Routing profiles, each serving its team's queue for voice and email | 2 | `aws_connect_routing_profile` |
| Email message templates, each shown to one routing profile | 2 | `connectracer_qconnect_message_template` |

```
hours of operation (24/7)
  ├─ queue A ──▶ routing profile A ◀── message template A (+ terms.pdf)
  └─ queue B ──▶ routing profile B ◀── message template B
```

Amazon Connect has no link between a template and a queue. A template is shown
to the agents whose **routing profile** is listed in `routing_profile_arns`, so
the routing profile is what ties a template to the queue it serves.

## Preconditions

- An Amazon Connect instance.
- The ID of its message-template knowledge base. Amazon Connect creates it when
  message templates are enabled; find it with:

  ```sh
  aws connect list-integration-associations \
    --instance-id <instance_id> \
    --integration-type Q_MESSAGE_TEMPLATES \
    --query 'IntegrationAssociationSummaryList[].IntegrationArn' --output text
  ```

  The knowledge base ID is the last part of the ARN. The example only adds
  templates to it; it never creates or deletes the knowledge base.

## Usage

```sh
terraform init
terraform apply \
  -var instance_id=<instance_id> \
  -var knowledge_base_id=<knowledge_base_id>
```

Apply the same configuration to every account and instance; only
`instance_id` and `knowledge_base_id` change.

## Templates and attachments

Each team's files live together in `templates/team-<x>/`:

- `body.html` is the email body, read with `file()`.
- Any other file listed in `local.teams[*].attachments` is attached to every
  email sent from the template. Its `source_hash` (`filesha256()`) makes
  Terraform upload the file again when it changes.

Placeholders such as `{{Attributes.Customer.FirstName}}` pass through
Terraform unchanged. Only `${...}` and `%{...}` are Terraform syntax, so avoid
them in templates you load with `templatefile()`.

Every change to a template's content, language, default attributes or
attachments is published as a new version and activated, so agents see the
change right after `terraform apply`. Renaming a template or moving it to
other routing profiles doesn't create a version.

## Clean up

```sh
terraform destroy -var instance_id=<instance_id> -var knowledge_base_id=<knowledge_base_id>
```

This removes the templates, routing profiles, queues and hours of operation the
example created. The knowledge base stays.
