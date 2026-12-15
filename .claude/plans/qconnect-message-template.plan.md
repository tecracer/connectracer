# Plan: `connectracer_qconnect_message_template` (Amazon Q in Connect email message templates)

**Complexity**: Medium-Large (one resource with nested attachments, KB type fix, end-to-end example)
**Status**: v5 - implemented and live-tested on da11c315 (2026-12-15)

## Summary
A new Terraform resource manages Amazon Q in Connect (Wisdom) **email** message templates,
including attachments, grouped by **routing profile** (`groupingConfiguration.criteria = RoutingProfileArn`).
Every content/attachment change is automatically published as a new version and activated.
An end-to-end example builds everything on a naked Amazon Connect instance: message-template
knowledge base + instance association, hours of operation, two queues, two routing profiles, two templates.

## Decisions (from user)
| # | Decision |
|---|---|
| Link | Template -> routing profile(s) via `groupingConfiguration`. No direct queue link exists in AWS. |
| KB | Example variable `knowledge_base_id` is **required**: the example reuses an existing message-template KB and never creates or deletes it. Live test uses `c1decc06-...` on `da11c315`. |
| KB safeguard | `connectracer_qconnect_knowledgebase` refuses to delete any knowledge base that still holds content (message templates, quick responses or contents, depending on type), unless `force_destroy = true`. |
| Channel | EMAIL only (schema shaped so SMS can be added later). |
| Versions | Automatic: create version (with content SHA-256) + activate after every content/attachment change. |
| Example | Creates hours of operation, queues, routing profiles. Must work on a naked instance. |
| Attachments | In scope. Nested `attachments` set on the template; each entry is a local file next to the template (`source` path + `source_hash`). |
| Default attributes | Only `agent_attributes`, `customer_profile_attributes`, `custom_attributes` for now. |

## Patterns to Mirror
| Category | Source | Pattern |
|---|---|---|
| Naming / registration | `provider/resource_qconnect_knowledgebase.go:60`, `provider/provider.go:141` | `<provider>_qconnect_*`, `New...Resource` |
| Client | `provider/resource_qconnect_knowledgebase.go:143` | `ProviderClients.QConnect` |
| Tags | `provider/tags_utils.go` | `ensureRequiredTags` (`AmazonConnectEnabled=True`), `tags` + computed `tags_all` |
| Not found | `provider/resource_connect_data_table_record.go:179,236` | `ResourceNotFoundException` -> `RemoveResource` |
| Eventual consistency | `provider/retry.go` | `retryOnEventualConsistency` |
| Throttling | `provider/provider.go:87` | SDK standard retryer, 25 attempts (already global) |
| Composite ID + import | `provider/resource_connect_data_table_record.go:254` + `_test.go:17` | ID round-trip unit tests |
| Tests | `provider/resource_connect_data_table_record_test.go` | Unit tests on pure mapping/decision functions; `TestAcc*` only under `TF_ACC` |
| Docs | `Makefile` (`make generate`) | `examples/resources/<type>/resource.tf` + `import.sh` -> `docs/resources/*.md` |

## Resource schema
```hcl
resource "connectracer_qconnect_message_template" "a" {
  knowledge_base_id = connectracer_qconnect_knowledgebase.templates.id   # ForceNew
  name              = "001 - Wismo Default"                               # metadata update
  description       = "Easy customer, first escalation"                   # metadata update
  channel_subtype   = "EMAIL"                                             # ForceNew, validator: EMAIL
  language          = "en_US"                                             # validator: API list

  content = {
    email = {
      subject = "Your enquiry [{{Attributes.Case.case_id}}]"
      body = {
        html       = file("${path.module}/templates/a.html")              # either/both
        plain_text = "..."
      }
      headers = [{ name = "...", value = "..." }]                         # max 15
    }
  }

  routing_profile_arns = [aws_connect_routing_profile.a.arn]             # -> groupingConfiguration

  default_attributes = {                                                  # optional (no system/case attrs yet)
    agent_attributes            = { first_name = "", last_name = "" }
    customer_profile_attributes = { first_name = "", last_name = "" }
    custom_attributes           = { ... }
  }

  attachments = [                                                         # optional set
    {
      name        = "terms.pdf"                                           # must include extension
      source      = "${path.module}/attachments/terms.pdf"
      source_hash = filesha256("${path.module}/attachments/terms.pdf")    # change trigger
    }
  ]

  tags = { ... }

  # computed: id (kb_id:template_id), message_template_id, arn (unqualified),
  # latest_version_arn, knowledge_base_arn, channel, attribute_types, content_sha256,
  # active_version_number, attachments[*].attachment_id, tags_all
}
```

### API mapping
| Change | Call(s) |
|---|---|
| create | `CreateMessageTemplate` -> `CreateMessageTemplateAttachment` per attachment -> `GetMessageTemplate` (SHA) -> `CreateMessageTemplateVersion(sha)` -> `ActivateMessageTemplate` |
| content / language / default_attributes | `UpdateMessageTemplate` (partial, `$LATEST`) |
| name / description / routing_profile_arns | `UpdateMessageTemplateMetadata` |
| attachments added / removed / `source_hash` changed | `DeleteMessageTemplateAttachment` + `CreateMessageTemplateAttachment` (no update API) |
| any of content, language, default_attributes, attachments changed | then new version + activate (checksum covers content, language, defaultAttributes, attachments) |
| tags | `TagResource` / `UntagResource` on the **unqualified** ARN (strip `:$LATEST`) |
| read | `GetMessageTemplate` (`$LATEST`) + `:$ACTIVE_VERSION` for `active_version_number`; 404 -> remove from state |
| delete | `DeactivateMessageTemplate` if active (verify need live) -> `DeleteMessageTemplate` (all versions) |
| import | `terraform import ... <knowledge_base_id>:<message_template_id>`; attachments imported as name + id only (`source` unknown -> documented) |

### Read normalization (from the real `GetMessageTemplate` sample)
- `messageTemplateArn` ends with `:$LATEST` -> `arn` stored without qualifier; qualified value in `latest_version_arn`.
- Body formats are unions `{ "content": "..." }` -> flattened to strings.
- `headers: []` from AWS == unset in config (no diff).
- `defaultAttributes` comes back padded with empty objects/strings never configured -> strip empty values on read; if not reliable, keep configured value.
- Attachment body is not readable (only pre-signed URL) -> change detection only via `source_hash`; drift only detected for name/presence.

## Example: `examples/resources/content-message-templates/` (naked instance or existing KB)
```
hours_of_operation (24/7)
  ├─ queue_a ──▶ routing_profile_a (EMAIL + VOICE/CHAT conc.) ◀── template_a (+ attachment)
  └─ queue_b ──▶ routing_profile_b                            ◀── template_b
knowledgebase MESSAGE_TEMPLATES ──(integration association Q_MESSAGE_TEMPLATES)──▶ instance
```
Files: `main.tf`, `variables.tf` (`instance_id`, `knowledge_base_id` (required), `region`, `name_prefix`), `outputs.tf`,
`templates/a/body.html`, `templates/a/terms.pdf`, `templates/b/body.html` (attachments live next to their template),
`README.md` (`{{...}}` placeholders vs `${...}`, apply/destroy, required IAM).

Templates use `var.knowledge_base_id` directly (required).

## Tasks
1. Agent Toolkit: verify existing `agent-toolkit` profile (`aws agent-toolkit list-available-skills --region us-east-1 --profile agent-toolkit`) and `aws-mcp` env; no reinstall without approval.
2. `provider/resource_qconnect_knowledgebase.go`: accept/document `MESSAGE_TEMPLATES`; check whether this type needs `server_side_encryption_configuration`; add `force_destroy` (default `false`): Delete calls `ListMessageTemplates` and fails with a clear error naming the remaining templates unless `force_destroy = true`. Unit-test the decision function.
3. `provider/resource_qconnect_message_template.go`: schema, validators, mapping, CRUD, publish logic, attachments, import.
4. `testdata/message_template_get.json`: user's sample, account/instance/agent IDs replaced with placeholders.
5. `provider/resource_qconnect_message_template_test.go`: fixture read normalization; plan<->SDK mapping; ID round-trip; change->call decisions (`needsContentUpdate`, `needsMetadataUpdate`, `attachmentsToReplace`, `needsPublish`); ARN qualifier strip.
6. Register in `provider/provider.go`.
7. `examples/resources/connectracer_qconnect_message_template/` (`resource.tf`, `import.sh`).
8. `examples/resources/content-message-templates/` as above.
9. `make generate`, `CHANGELOG.md`.
10. Validate: `go build ./... && go vet ./... && go test ./provider/ -run 'MessageTemplate|KnowledgeBase'`; then live `terraform apply` + second `plan` (must be empty) + `destroy` - target instance to be confirmed.

## Risks
| Risk | Likelihood | Mitigation |
|---|---|---|
| Test instance `da11c315-...` already has a `Q_MESSAGE_TEMPLATES` KB | Certain | Live test in reuse mode (`knowledge_base_id = c1decc06-...`); create mode only validated by `terraform validate`/plan |
| `examples/resources/` is scanned by doc generation; a non-resource folder name may confuse `tfplugindocs` | Low | Run `make generate` and check no stray doc page appears |
| Spurious diffs from padded `defaultAttributes` | High | Normalization + fixture test; second `plan` must be empty |
| EMAIL channel in routing profile on a naked instance may need email enabled on the instance | Medium | Verify live; document in README |
| `MESSAGE_TEMPLATES` KB may require KMS encryption config | Medium | Verify on create; add KMS key to example if required |
| Attachment size/type limits unknown | Medium | Look up limits; validate extension; small sample file |
| Delete while version active | Medium | Deactivate first if needed |
| Deleting a KB wipes templates agents built in the admin website | Medium | `force_destroy` safeguard; in reuse mode the example never touches the KB |

## Acceptance
- [ ] Example applies on a naked instance with only `instance_id` set
- [ ] Second `terraform plan` shows no changes
- [ ] Changing HTML or attachment creates + activates a new version
- [ ] Routing profile change updates grouping without a new version
- [ ] Import round-trips
- [ ] `terraform destroy` leaves the instance as it was (existing KB untouched)
- [ ] Deleting a KB that still holds templates fails unless `force_destroy = true`
- [ ] Unit tests pass, docs generated
