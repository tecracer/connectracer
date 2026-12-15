// Copyright tecRacer Group 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"unicode"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/qconnect"
	"github.com/aws/aws-sdk-go-v2/service/qconnect/types"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	frameworktypes "github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var _ resource.Resource = &QConnectMessageTemplateResource{}
var _ resource.ResourceWithImportState = &QConnectMessageTemplateResource{}
var _ resource.ResourceWithModifyPlan = &QConnectMessageTemplateResource{}
var _ resource.ResourceWithValidateConfig = &QConnectMessageTemplateResource{}

// routingProfileGroupingCriteria is the only grouping AWS offers: a template
// is shown to agents whose routing profile is listed in the grouping values.
const routingProfileGroupingCriteria = "RoutingProfileArn"

// messageTemplateLanguages are the language codes CreateMessageTemplate accepts.
var messageTemplateLanguages = []string{
	"de_DE", "en_US", "es_ES", "fr_FR", "id_ID", "it_IT", "ja_JP", "ko_KR", "pt_BR", "zh_CN", "zh_TW",
}

func NewQConnectMessageTemplateResource() resource.Resource {
	return &QConnectMessageTemplateResource{}
}

// QConnectMessageTemplateResource manages an Amazon Q in Connect message template.
type QConnectMessageTemplateResource struct {
	client *qconnect.Client
}

// QConnectMessageTemplateResourceModel describes the resource data model.
type QConnectMessageTemplateResourceModel struct {
	ID                  frameworktypes.String                  `tfsdk:"id"`
	KnowledgeBaseID     frameworktypes.String                  `tfsdk:"knowledge_base_id"`
	MessageTemplateID   frameworktypes.String                  `tfsdk:"message_template_id"`
	Arn                 frameworktypes.String                  `tfsdk:"arn"`
	LatestVersionArn    frameworktypes.String                  `tfsdk:"latest_version_arn"`
	KnowledgeBaseArn    frameworktypes.String                  `tfsdk:"knowledge_base_arn"`
	Name                frameworktypes.String                  `tfsdk:"name"`
	Description         frameworktypes.String                  `tfsdk:"description"`
	ChannelSubtype      frameworktypes.String                  `tfsdk:"channel_subtype"`
	Channel             frameworktypes.String                  `tfsdk:"channel"`
	Language            frameworktypes.String                  `tfsdk:"language"`
	Content             *MessageTemplateContentModel           `tfsdk:"content"`
	RoutingProfileArns  frameworktypes.Set                     `tfsdk:"routing_profile_arns"`
	DefaultAttributes   *MessageTemplateDefaultAttributesModel `tfsdk:"default_attributes"`
	Attachments         []MessageTemplateAttachmentModel       `tfsdk:"attachments"`
	AttachmentIDs       frameworktypes.Map                     `tfsdk:"attachment_ids"`
	AttributeTypes      frameworktypes.List                    `tfsdk:"attribute_types"`
	ContentSha256       frameworktypes.String                  `tfsdk:"content_sha256"`
	ActiveVersionNumber frameworktypes.Int64                   `tfsdk:"active_version_number"`
	Tags                frameworktypes.Map                     `tfsdk:"tags"`
}

// MessageTemplateContentModel holds the channel-specific content. Only email for now.
type MessageTemplateContentModel struct {
	Email *EmailMessageTemplateContentModel `tfsdk:"email"`
}

// EmailMessageTemplateContentModel is the content of an email message template.
type EmailMessageTemplateContentModel struct {
	Subject frameworktypes.String          `tfsdk:"subject"`
	Body    *EmailMessageTemplateBodyModel `tfsdk:"body"`
	Headers []EmailHeaderModel             `tfsdk:"headers"`
}

// EmailMessageTemplateBodyModel flattens the API's `{ "content": "..." }` unions to strings.
type EmailMessageTemplateBodyModel struct {
	Html      frameworktypes.String `tfsdk:"html"`
	PlainText frameworktypes.String `tfsdk:"plain_text"`
}

// EmailHeaderModel is one additional email header.
type EmailHeaderModel struct {
	Name  frameworktypes.String `tfsdk:"name"`
	Value frameworktypes.String `tfsdk:"value"`
}

// MessageTemplateDefaultAttributesModel holds default values for template placeholders.
type MessageTemplateDefaultAttributesModel struct {
	AgentAttributes           *MessageTemplateAgentAttributesModel `tfsdk:"agent_attributes"`
	CustomerProfileAttributes frameworktypes.Map                   `tfsdk:"customer_profile_attributes"`
	CustomAttributes          frameworktypes.Map                   `tfsdk:"custom_attributes"`
}

// MessageTemplateAgentAttributesModel holds default agent attribute values.
type MessageTemplateAgentAttributesModel struct {
	FirstName frameworktypes.String `tfsdk:"first_name"`
	LastName  frameworktypes.String `tfsdk:"last_name"`
}

// MessageTemplateAttachmentModel is a local file uploaded as a template attachment.
type MessageTemplateAttachmentModel struct {
	Name       frameworktypes.String `tfsdk:"name"`
	Source     frameworktypes.String `tfsdk:"source"`
	SourceHash frameworktypes.String `tfsdk:"source_hash"`
}

func (r *QConnectMessageTemplateResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_qconnect_message_template"
}

func (r *QConnectMessageTemplateResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	useState := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}

	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an Amazon Q in Connect (Wisdom) email message template in a `MESSAGE_TEMPLATES` knowledge base, " +
			"including attachments. The template is shown to agents whose routing profile is listed in `routing_profile_arns`. " +
			"Every change to content, language, default attributes or attachments is published as a new version and activated, " +
			"so agents always see what Terraform applied.\n\n" +
			"Template placeholders such as `{{Attributes.Customer.FirstName}}` pass through Terraform unchanged; only `${` and `%{` " +
			"are interpreted by Terraform.",

		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of this resource: `<knowledge_base_id>:<message_template_id>`.",
				Computed:            true,
				PlanModifiers:       useState,
			},
			"knowledge_base_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the `MESSAGE_TEMPLATES` knowledge base that holds the template. Changing it replaces the template.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"message_template_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the message template.",
				Computed:            true,
				PlanModifiers:       useState,
			},
			"arn": schema.StringAttribute{
				MarkdownDescription: "The ARN of the message template, without a version qualifier.",
				Computed:            true,
				PlanModifiers:       useState,
			},
			"latest_version_arn": schema.StringAttribute{
				MarkdownDescription: "The ARN of the template's `$LATEST` version.",
				Computed:            true,
				PlanModifiers:       useState,
			},
			"knowledge_base_arn": schema.StringAttribute{
				MarkdownDescription: "The ARN of the knowledge base.",
				Computed:            true,
				PlanModifiers:       useState,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the template, unique within the knowledge base.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "The description of the template. Removing it from the configuration keeps the current description.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       useState,
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"channel_subtype": schema.StringAttribute{
				MarkdownDescription: "The channel of the template. Only `EMAIL` is supported. Changing it replaces the template.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.OneOf(string(types.ChannelSubtypeEmail))},
			},
			"channel": schema.StringAttribute{
				MarkdownDescription: "The channel AWS reports for the template.",
				Computed:            true,
				PlanModifiers:       useState,
			},
			"language": schema.StringAttribute{
				MarkdownDescription: "The language of the template, for example `en_US` or `de_DE`. Removing it from the configuration keeps the current language.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       useState,
				Validators:          []validator.String{stringvalidator.OneOf(messageTemplateLanguages...)},
			},
			"content": schema.SingleNestedAttribute{
				MarkdownDescription: "The content of the template.",
				Required:            true,
				Attributes: map[string]schema.Attribute{
					"email": schema.SingleNestedAttribute{
						MarkdownDescription: "The content of an email template.",
						Required:            true,
						Attributes: map[string]schema.Attribute{
							"subject": schema.StringAttribute{
								MarkdownDescription: "The subject line.",
								Optional:            true,
								Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
							},
							"body": schema.SingleNestedAttribute{
								MarkdownDescription: "The body, as HTML, plain text or both.",
								Optional:            true,
								Attributes: map[string]schema.Attribute{
									"html": schema.StringAttribute{
										MarkdownDescription: "The HTML body. Use `file()` or `templatefile()` to keep it next to the configuration.",
										Optional:            true,
										Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
									},
									"plain_text": schema.StringAttribute{
										MarkdownDescription: "The plain-text body.",
										Optional:            true,
										Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
									},
								},
							},
							"headers": schema.ListNestedAttribute{
								MarkdownDescription: "Additional email headers, at most 15.",
								Optional:            true,
								Validators:          []validator.List{listvalidator.SizeAtMost(15)},
								NestedObject: schema.NestedAttributeObject{
									Attributes: map[string]schema.Attribute{
										"name": schema.StringAttribute{
											MarkdownDescription: "The header name.",
											Required:            true,
											Validators:          []validator.String{stringvalidator.LengthBetween(1, 126)},
										},
										"value": schema.StringAttribute{
											MarkdownDescription: "The header value.",
											Required:            true,
											Validators:          []validator.String{stringvalidator.LengthBetween(1, 870)},
										},
									},
								},
							},
						},
					},
				},
			},
			"routing_profile_arns": schema.SetAttribute{
				MarkdownDescription: "The ARNs of the Amazon Connect routing profiles whose agents see this template. Changing them does not create a new version.",
				Optional:            true,
				ElementType:         frameworktypes.StringType,
			},
			"default_attributes": schema.SingleNestedAttribute{
				MarkdownDescription: "Default values for placeholders that have no value when the template is used.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"agent_attributes": schema.SingleNestedAttribute{
						MarkdownDescription: "Defaults for `{{Attributes.Agent.*}}`.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"first_name": schema.StringAttribute{
								MarkdownDescription: "Default agent first name.",
								Optional:            true,
								Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
							},
							"last_name": schema.StringAttribute{
								MarkdownDescription: "Default agent last name.",
								Optional:            true,
								Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
							},
						},
					},
					"customer_profile_attributes": schema.MapAttribute{
						MarkdownDescription: "Defaults for `{{Attributes.Customer.*}}`, keyed by the snake_case attribute name, " +
							"for example `first_name`, `last_name`, `email_address` or `billing_postal_code`.",
						Optional:    true,
						ElementType: frameworktypes.StringType,
						Validators: []validator.Map{
							mapvalidator.KeysAre(stringvalidator.OneOf(customerProfileAttributeKeys()...)),
							mapvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
						},
					},
					"custom_attributes": schema.MapAttribute{
						MarkdownDescription: "Defaults for `{{Attributes.Custom.*}}`.",
						Optional:            true,
						ElementType:         frameworktypes.StringType,
						Validators:          []validator.Map{mapvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
					},
				},
			},
			"attachments": schema.SetNestedAttribute{
				MarkdownDescription: "Local files attached to every email sent from the template. AWS never returns an attachment's " +
					"content, so a changed file is only noticed through `source_hash`: set it to `filesha256(source)`.",
				Optional: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							MarkdownDescription: "The file name recipients see, including its extension.",
							Required:            true,
							Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"source": schema.StringAttribute{
							MarkdownDescription: "The path of the local file, for example `\"${path.module}/templates/a/terms.pdf\"`.",
							Required:            true,
						},
						"source_hash": schema.StringAttribute{
							MarkdownDescription: "The SHA-256 of the file, `filesha256(source)`. A new hash uploads the file again.",
							Required:            true,
						},
					},
				},
			},
			"attachment_ids": schema.MapAttribute{
				MarkdownDescription: "The attachment IDs AWS assigned, keyed by attachment name.",
				Computed:            true,
				ElementType:         frameworktypes.StringType,
				PlanModifiers:       []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			},
			"attribute_types": schema.ListAttribute{
				MarkdownDescription: "The attribute types the template's placeholders use, for example `AGENT` or `CUSTOMER_PROFILE`.",
				Computed:            true,
				ElementType:         frameworktypes.StringType,
				PlanModifiers:       []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"content_sha256": schema.StringAttribute{
				MarkdownDescription: "The checksum AWS computes over content, language, default attributes and attachments.",
				Computed:            true,
				PlanModifiers:       useState,
			},
			"active_version_number": schema.Int64Attribute{
				MarkdownDescription: "The version agents currently see.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"tags": schema.MapAttribute{
				MarkdownDescription: "Tags for the template.",
				Optional:            true,
				ElementType:         frameworktypes.StringType,
			},
		},
	}
}

func (r *QConnectMessageTemplateResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	clients, ok := req.ProviderData.(*ProviderClients)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *ProviderClients, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	r.client = clients.QConnect
}

// ValidateConfig rejects two attachments with the same name: AWS keys them by name.
func (r *QConnectMessageTemplateResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var attachments frameworktypes.Set
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("attachments"), &attachments)...)
	if resp.Diagnostics.HasError() || attachments.IsNull() || attachments.IsUnknown() {
		return
	}

	var models []MessageTemplateAttachmentModel
	resp.Diagnostics.Append(attachments.ElementsAs(ctx, &models, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	seen := map[string]bool{}
	for _, a := range models {
		if a.Name.IsUnknown() || a.Name.IsNull() {
			continue
		}
		if seen[a.Name.ValueString()] {
			resp.Diagnostics.AddAttributeError(path.Root("attachments"), "Duplicate attachment name",
				fmt.Sprintf("Two attachments are named %q. Each attachment of a template needs its own name.", a.Name.ValueString()))
		}
		seen[a.Name.ValueString()] = true
	}
}

// ModifyPlan marks the version-related attributes unknown when a change will
// publish a new version, so Terraform shows them as "known after apply".
func (r *QConnectMessageTemplateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}

	var planContent, stateContent, planAttributes, stateAttributes frameworktypes.Object
	var planLanguage, stateLanguage frameworktypes.String
	var planAttachments, stateAttachments frameworktypes.Set
	for _, d := range []diag.Diagnostics{
		req.Plan.GetAttribute(ctx, path.Root("content"), &planContent),
		req.State.GetAttribute(ctx, path.Root("content"), &stateContent),
		req.Plan.GetAttribute(ctx, path.Root("default_attributes"), &planAttributes),
		req.State.GetAttribute(ctx, path.Root("default_attributes"), &stateAttributes),
		req.Plan.GetAttribute(ctx, path.Root("language"), &planLanguage),
		req.State.GetAttribute(ctx, path.Root("language"), &stateLanguage),
		req.Plan.GetAttribute(ctx, path.Root("attachments"), &planAttachments),
		req.State.GetAttribute(ctx, path.Root("attachments"), &stateAttachments),
	} {
		resp.Diagnostics.Append(d...)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	attachmentsChanged := !planAttachments.Equal(stateAttachments)
	contentChanged := attachmentsChanged || !planContent.Equal(stateContent) ||
		!planAttributes.Equal(stateAttributes) || !planLanguage.Equal(stateLanguage)

	if contentChanged {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("content_sha256"), frameworktypes.StringUnknown())...)
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("active_version_number"), frameworktypes.Int64Unknown())...)
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("attribute_types"), frameworktypes.ListUnknown(frameworktypes.StringType))...)
	}
	if attachmentsChanged {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("attachment_ids"), frameworktypes.MapUnknown(frameworktypes.StringType))...)
	}
}

func (r *QConnectMessageTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan QConnectMessageTemplateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	knowledgeBaseID := plan.KnowledgeBaseID.ValueString()

	attributes, diags := messageTemplateAttributesToAPI(ctx, plan.DefaultAttributes)
	resp.Diagnostics.Append(diags...)
	routingProfileArns, diags := stringSetToSlice(ctx, plan.RoutingProfileArns)
	resp.Diagnostics.Append(diags...)
	tags, diags := stringMapToGo(ctx, plan.Tags)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	input := &qconnect.CreateMessageTemplateInput{
		KnowledgeBaseId:   aws.String(knowledgeBaseID),
		ChannelSubtype:    types.ChannelSubtype(plan.ChannelSubtype.ValueString()),
		Name:              plan.Name.ValueStringPointer(),
		Description:       knownStringPointer(plan.Description),
		Language:          knownStringPointer(plan.Language),
		Content:           messageTemplateContentToAPI(plan.Content),
		DefaultAttributes: attributes,
		Tags:              tags,
	}
	if len(routingProfileArns) > 0 {
		input.GroupingConfiguration = routingProfileGroupingToAPI(routingProfileArns)
	}

	tflog.Debug(ctx, "Creating Q Connect message template", map[string]any{"knowledge_base_id": knowledgeBaseID, "name": plan.Name.ValueString()})

	var out *qconnect.CreateMessageTemplateOutput
	err := retryOnEventualConsistency(ctx, isMessageTemplatePropagationError, func() error {
		var err error
		out, err = r.client.CreateMessageTemplate(ctx, input)
		return err
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating Q Connect message template", err.Error())
		return
	}
	templateID := aws.ToString(out.MessageTemplate.MessageTemplateId)

	// Save what exists so far: if an attachment or the publish fails, Terraform
	// keeps track of the template and marks it tainted instead of orphaning it.
	resp.Diagnostics.Append(r.applyComputed(ctx, knowledgeBaseID, templateID, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)

	for _, a := range sortedAttachments(plan.Attachments) {
		if err := r.uploadAttachment(ctx, knowledgeBaseID, templateID, a); err != nil {
			resp.Diagnostics.AddError("Error uploading message template attachment", err.Error())
			return
		}
	}

	if err := r.publish(ctx, knowledgeBaseID, templateID); err != nil {
		resp.Diagnostics.AddError("Error publishing Q Connect message template", err.Error())
		return
	}

	resp.Diagnostics.Append(r.applyComputed(ctx, knowledgeBaseID, templateID, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *QConnectMessageTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state QConnectMessageTemplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	knowledgeBaseID, templateID, err := parseMessageTemplateID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid message template ID", err.Error())
		return
	}

	latest, found, err := r.getMessageTemplate(ctx, knowledgeBaseID, templateID, "")
	if err != nil {
		resp.Diagnostics.AddError("Error reading Q Connect message template", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(messageTemplateModelFromAPI(ctx, latest, &state)...)

	active, err := r.activeVersionNumber(ctx, knowledgeBaseID, templateID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Q Connect message template active version", err.Error())
		return
	}
	state.ActiveVersionNumber = active

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *QConnectMessageTemplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state QConnectMessageTemplateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	knowledgeBaseID, templateID, err := parseMessageTemplateID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid message template ID", err.Error())
		return
	}

	changes := messageTemplateChangesBetween(plan, state)

	if changes.metadata {
		routingProfileArns, diags := stringSetToSlice(ctx, plan.RoutingProfileArns)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		err := retryOnEventualConsistency(ctx, isMessageTemplatePropagationError, func() error {
			_, err := r.client.UpdateMessageTemplateMetadata(ctx, &qconnect.UpdateMessageTemplateMetadataInput{
				KnowledgeBaseId:       aws.String(knowledgeBaseID),
				MessageTemplateId:     aws.String(templateID),
				Name:                  plan.Name.ValueStringPointer(),
				Description:           knownStringPointer(plan.Description),
				GroupingConfiguration: routingProfileGroupingToAPI(routingProfileArns),
			})
			return err
		})
		if err != nil {
			resp.Diagnostics.AddError("Error updating Q Connect message template metadata", err.Error())
			return
		}
	}

	if changes.content {
		attributes, diags := messageTemplateAttributesToAPI(ctx, plan.DefaultAttributes)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		if attributes == nil {
			// A nil value would leave the current defaults in place: send an empty set to clear them.
			attributes = &types.MessageTemplateAttributes{}
		}
		_, err := r.client.UpdateMessageTemplate(ctx, &qconnect.UpdateMessageTemplateInput{
			KnowledgeBaseId:   aws.String(knowledgeBaseID),
			MessageTemplateId: aws.String(templateID),
			Content:           messageTemplateContentToAPI(plan.Content),
			Language:          knownStringPointer(plan.Language),
			DefaultAttributes: attributes,
		})
		if err != nil {
			resp.Diagnostics.AddError("Error updating Q Connect message template", err.Error())
			return
		}
	}

	attachmentIDs, diags := stringMapToGo(ctx, state.AttachmentIDs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	deleteIDs, create := messageTemplateAttachmentChanges(plan.Attachments, state.Attachments, attachmentIDs)
	for _, id := range deleteIDs {
		_, err := r.client.DeleteMessageTemplateAttachment(ctx, &qconnect.DeleteMessageTemplateAttachmentInput{
			KnowledgeBaseId:   aws.String(knowledgeBaseID),
			MessageTemplateId: aws.String(templateID),
			AttachmentId:      aws.String(id),
		})
		if err != nil && !isNotFound(err) {
			resp.Diagnostics.AddError("Error deleting message template attachment", err.Error())
			return
		}
	}
	for _, a := range create {
		if err := r.uploadAttachment(ctx, knowledgeBaseID, templateID, a); err != nil {
			resp.Diagnostics.AddError("Error uploading message template attachment", err.Error())
			return
		}
	}

	if !plan.Tags.Equal(state.Tags) {
		if err := r.updateTags(ctx, unqualifiedMessageTemplateArn(state.Arn.ValueString()), state.Tags, plan.Tags); err != nil {
			resp.Diagnostics.AddError("Error updating Q Connect message template tags", err.Error())
			return
		}
	}

	if changes.content || len(deleteIDs) > 0 || len(create) > 0 || state.ActiveVersionNumber.IsNull() {
		if err := r.publish(ctx, knowledgeBaseID, templateID); err != nil {
			resp.Diagnostics.AddError("Error publishing Q Connect message template", err.Error())
			return
		}
	}

	resp.Diagnostics.Append(r.applyComputed(ctx, knowledgeBaseID, templateID, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *QConnectMessageTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state QConnectMessageTemplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	knowledgeBaseID, templateID, err := parseMessageTemplateID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid message template ID", err.Error())
		return
	}

	active, err := r.activeVersionNumber(ctx, knowledgeBaseID, templateID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Q Connect message template active version", err.Error())
		return
	}
	if !active.IsNull() {
		_, err := r.client.DeactivateMessageTemplate(ctx, &qconnect.DeactivateMessageTemplateInput{
			KnowledgeBaseId:   aws.String(knowledgeBaseID),
			MessageTemplateId: aws.String(templateID),
			VersionNumber:     aws.Int64(active.ValueInt64()),
		})
		if err != nil && !isNotFound(err) {
			resp.Diagnostics.AddError("Error deactivating Q Connect message template", err.Error())
			return
		}
	}

	_, err = r.client.DeleteMessageTemplate(ctx, &qconnect.DeleteMessageTemplateInput{
		KnowledgeBaseId:   aws.String(knowledgeBaseID),
		MessageTemplateId: aws.String(templateID),
	})
	if err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Error deleting Q Connect message template", err.Error())
		return
	}

	tflog.Trace(ctx, "Deleted Q Connect message template", map[string]any{"id": state.ID.ValueString()})
}

func (r *QConnectMessageTemplateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	knowledgeBaseID, templateID, err := parseMessageTemplateID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("knowledge_base_id"), knowledgeBaseID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("message_template_id"), templateID)...)
}

// applyComputed reads the template back and copies only the attributes AWS
// computes into model, keeping the planned values of everything the user set.
func (r *QConnectMessageTemplateResource) applyComputed(ctx context.Context, knowledgeBaseID, templateID string, model *QConnectMessageTemplateResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	var latest *types.ExtendedMessageTemplateData
	err := retryOnEventualConsistency(ctx, isNotFound, func() error {
		got, found, err := r.getMessageTemplate(ctx, knowledgeBaseID, templateID, "")
		if err == nil && !found {
			return &types.ResourceNotFoundException{Message: aws.String("message template " + templateID + " not visible yet")}
		}
		latest = got
		return err
	})
	if err != nil {
		diags.AddError("Error reading Q Connect message template", err.Error())
		return diags
	}

	read := *model
	diags.Append(messageTemplateModelFromAPI(ctx, latest, &read)...)

	model.ID = read.ID
	model.MessageTemplateID = read.MessageTemplateID
	model.Arn = read.Arn
	model.LatestVersionArn = read.LatestVersionArn
	model.KnowledgeBaseArn = read.KnowledgeBaseArn
	model.Channel = read.Channel
	model.AttributeTypes = read.AttributeTypes
	model.ContentSha256 = read.ContentSha256
	model.AttachmentIDs = read.AttachmentIDs
	if model.Description.IsUnknown() {
		model.Description = read.Description
	}
	if model.Language.IsUnknown() {
		model.Language = read.Language
	}

	active, err := r.activeVersionNumber(ctx, knowledgeBaseID, templateID)
	if err != nil {
		diags.AddError("Error reading Q Connect message template active version", err.Error())
		return diags
	}
	model.ActiveVersionNumber = active

	return diags
}

// getMessageTemplate reads one version of a template; qualifier "" means $LATEST.
func (r *QConnectMessageTemplateResource) getMessageTemplate(ctx context.Context, knowledgeBaseID, templateID, qualifier string) (*types.ExtendedMessageTemplateData, bool, error) {
	out, err := r.client.GetMessageTemplate(ctx, &qconnect.GetMessageTemplateInput{
		KnowledgeBaseId:   aws.String(knowledgeBaseID),
		MessageTemplateId: aws.String(templateID + qualifier),
	})
	if err != nil {
		if isNotFound(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if out.MessageTemplate == nil {
		return nil, false, nil
	}
	return out.MessageTemplate, true, nil
}

// activeVersionNumber returns the active version, or null if no version is active.
func (r *QConnectMessageTemplateResource) activeVersionNumber(ctx context.Context, knowledgeBaseID, templateID string) (frameworktypes.Int64, error) {
	active, found, err := r.getMessageTemplate(ctx, knowledgeBaseID, templateID, ":$ACTIVE_VERSION")
	if err != nil {
		var validation *types.ValidationException
		if errors.As(err, &validation) {
			// Assumed: AWS may answer a template without an active version with a validation error.
			return frameworktypes.Int64Null(), nil
		}
		return frameworktypes.Int64Null(), err
	}
	if !found || active.VersionNumber == nil {
		return frameworktypes.Int64Null(), nil
	}
	return frameworktypes.Int64Value(*active.VersionNumber), nil
}

// publish creates a version from exactly what $LATEST holds now and activates it.
func (r *QConnectMessageTemplateResource) publish(ctx context.Context, knowledgeBaseID, templateID string) error {
	return retryOnEventualConsistency(ctx, isMessageTemplateConflict, func() error {
		latest, found, err := r.getMessageTemplate(ctx, knowledgeBaseID, templateID, "")
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("message template %s not found while publishing", templateID)
		}

		version, err := r.client.CreateMessageTemplateVersion(ctx, &qconnect.CreateMessageTemplateVersionInput{
			KnowledgeBaseId:              aws.String(knowledgeBaseID),
			MessageTemplateId:            aws.String(templateID),
			MessageTemplateContentSha256: latest.MessageTemplateContentSha256,
		})
		if err != nil {
			return err
		}
		if version.MessageTemplate == nil || version.MessageTemplate.VersionNumber == nil {
			return fmt.Errorf("CreateMessageTemplateVersion returned no version number for %s", templateID)
		}
		if aws.ToBool(version.MessageTemplate.IsActive) {
			// Nothing changed since the active version: CreateMessageTemplateVersion returned it again.
			return nil
		}

		_, err = r.client.ActivateMessageTemplate(ctx, &qconnect.ActivateMessageTemplateInput{
			KnowledgeBaseId:   aws.String(knowledgeBaseID),
			MessageTemplateId: aws.String(templateID),
			VersionNumber:     version.MessageTemplate.VersionNumber,
		})
		return err
	})
}

func (r *QConnectMessageTemplateResource) uploadAttachment(ctx context.Context, knowledgeBaseID, templateID string, a MessageTemplateAttachmentModel) error {
	body, err := messageTemplateAttachmentBody(a.Source.ValueString(), a.SourceHash.ValueString())
	if err != nil {
		return err
	}
	_, err = r.client.CreateMessageTemplateAttachment(ctx, &qconnect.CreateMessageTemplateAttachmentInput{
		KnowledgeBaseId:    aws.String(knowledgeBaseID),
		MessageTemplateId:  aws.String(templateID),
		Name:               a.Name.ValueStringPointer(),
		Body:               aws.String(body),
		ContentDisposition: types.ContentDispositionAttachment,
	})
	if err != nil {
		return fmt.Errorf("attachment %q: %w", a.Name.ValueString(), err)
	}
	return nil
}

func (r *QConnectMessageTemplateResource) updateTags(ctx context.Context, arn string, oldTags, newTags frameworktypes.Map) error {
	oldMap, diags := stringMapToGo(ctx, oldTags)
	if diags.HasError() {
		return fmt.Errorf("reading old tags")
	}
	newMap, diags := stringMapToGo(ctx, newTags)
	if diags.HasError() {
		return fmt.Errorf("reading new tags")
	}

	var remove []string
	for k := range oldMap {
		if _, ok := newMap[k]; !ok {
			remove = append(remove, k)
		}
	}
	sort.Strings(remove)
	if len(remove) > 0 {
		if _, err := r.client.UntagResource(ctx, &qconnect.UntagResourceInput{ResourceArn: aws.String(arn), TagKeys: remove}); err != nil {
			return err
		}
	}
	if len(newMap) > 0 {
		if _, err := r.client.TagResource(ctx, &qconnect.TagResourceInput{ResourceArn: aws.String(arn), Tags: newMap}); err != nil {
			return err
		}
	}
	return nil
}

// --- pure helpers, unit tested -------------------------------------------------

func composeMessageTemplateID(knowledgeBaseID, templateID string) string {
	return knowledgeBaseID + ":" + templateID
}

func parseMessageTemplateID(id string) (string, string, error) {
	parts := strings.Split(id, ":")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.Contains(id, "/") {
		return "", "", fmt.Errorf("expected <knowledge_base_id>:<message_template_id>, got %q", id)
	}
	return parts[0], parts[1], nil
}

// unqualifiedMessageTemplateArn strips a version qualifier such as `:$LATEST`
// or `:3`; tagging needs the ARN of the template itself.
func unqualifiedMessageTemplateArn(arn string) string {
	slash := strings.LastIndex(arn, "/")
	if slash < 0 {
		return arn
	}
	if colon := strings.Index(arn[slash:], ":"); colon >= 0 {
		return arn[:slash+colon]
	}
	return arn
}

type messageTemplateChanges struct {
	content  bool // content, language or default attributes: needs UpdateMessageTemplate and a new version
	metadata bool // name, description or routing profiles: UpdateMessageTemplateMetadata, no new version
}

func messageTemplateChangesBetween(plan, state QConnectMessageTemplateResourceModel) messageTemplateChanges {
	return messageTemplateChanges{
		content: !reflect.DeepEqual(plan.Content, state.Content) ||
			!plan.Language.Equal(state.Language) ||
			!reflect.DeepEqual(plan.DefaultAttributes, state.DefaultAttributes),
		metadata: !plan.Name.Equal(state.Name) ||
			!plan.Description.Equal(state.Description) ||
			!plan.RoutingProfileArns.Equal(state.RoutingProfileArns),
	}
}

// messageTemplateModelFromAPI writes what AWS returns into model. model's
// current values decide how empty AWS values are shown, so an empty list or
// map in the configuration doesn't flip to null and back.
func messageTemplateModelFromAPI(ctx context.Context, api *types.ExtendedMessageTemplateData, model *QConnectMessageTemplateResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	knowledgeBaseID := aws.ToString(api.KnowledgeBaseId)
	templateID := aws.ToString(api.MessageTemplateId)

	model.ID = frameworktypes.StringValue(composeMessageTemplateID(knowledgeBaseID, templateID))
	model.KnowledgeBaseID = frameworktypes.StringValue(knowledgeBaseID)
	model.MessageTemplateID = frameworktypes.StringValue(templateID)
	model.Arn = frameworktypes.StringValue(unqualifiedMessageTemplateArn(aws.ToString(api.MessageTemplateArn)))
	model.LatestVersionArn = frameworktypes.StringPointerValue(api.MessageTemplateArn)
	model.KnowledgeBaseArn = frameworktypes.StringPointerValue(api.KnowledgeBaseArn)
	model.Name = frameworktypes.StringPointerValue(api.Name)
	model.Description = frameworktypes.StringPointerValue(api.Description)
	model.ChannelSubtype = frameworktypes.StringValue(string(api.ChannelSubtype))
	model.Channel = frameworktypes.StringPointerValue(api.Channel)
	model.Language = frameworktypes.StringPointerValue(api.Language)
	model.ContentSha256 = frameworktypes.StringPointerValue(api.MessageTemplateContentSha256)
	model.Content = messageTemplateContentFromAPI(api.Content, model.Content)
	model.DefaultAttributes = messageTemplateAttributesFromAPI(ctx, api.DefaultAttributes, model.DefaultAttributes)

	// SetValueFrom and MapValueFrom turn a nil slice or map into null, so empty
	// values from config are rebuilt explicitly.
	arns := routingProfileArnsFromGrouping(api.GroupingConfiguration)
	if len(arns) == 0 && isEmptyKnownSet(model.RoutingProfileArns) {
		model.RoutingProfileArns = frameworktypes.SetValueMust(frameworktypes.StringType, []attr.Value{})
	} else if len(arns) == 0 {
		model.RoutingProfileArns = frameworktypes.SetNull(frameworktypes.StringType)
	} else {
		set, d := frameworktypes.SetValueFrom(ctx, frameworktypes.StringType, arns)
		diags.Append(d...)
		model.RoutingProfileArns = set
	}

	attributeTypes := make([]string, 0, len(api.AttributeTypes))
	for _, t := range api.AttributeTypes {
		attributeTypes = append(attributeTypes, string(t))
	}
	list, d := frameworktypes.ListValueFrom(ctx, frameworktypes.StringType, attributeTypes)
	diags.Append(d...)
	model.AttributeTypes = list

	attachments, ids := messageTemplateAttachmentsFromAPI(api.Attachments, model.Attachments)
	model.Attachments = attachments
	idMap, d := frameworktypes.MapValueFrom(ctx, frameworktypes.StringType, ids)
	diags.Append(d...)
	model.AttachmentIDs = idMap

	if len(api.Tags) == 0 && isEmptyKnownMap(model.Tags) {
		model.Tags = frameworktypes.MapValueMust(frameworktypes.StringType, map[string]attr.Value{})
	} else if len(api.Tags) == 0 {
		model.Tags = frameworktypes.MapNull(frameworktypes.StringType)
	} else {
		tags, d := frameworktypes.MapValueFrom(ctx, frameworktypes.StringType, api.Tags)
		diags.Append(d...)
		model.Tags = tags
	}

	return diags
}

func messageTemplateContentToAPI(m *MessageTemplateContentModel) types.MessageTemplateContentProvider {
	if m == nil || m.Email == nil {
		return nil
	}

	email := types.EmailMessageTemplateContent{Subject: knownStringPointer(m.Email.Subject)}
	if b := m.Email.Body; b != nil {
		email.Body = &types.EmailMessageTemplateContentBody{}
		if v := knownStringPointer(b.Html); v != nil {
			email.Body.Html = &types.MessageTemplateBodyContentProviderMemberContent{Value: *v}
		}
		if v := knownStringPointer(b.PlainText); v != nil {
			email.Body.PlainText = &types.MessageTemplateBodyContentProviderMemberContent{Value: *v}
		}
	}
	if m.Email.Headers != nil {
		email.Headers = make([]types.EmailHeader, 0, len(m.Email.Headers))
		for _, h := range m.Email.Headers {
			email.Headers = append(email.Headers, types.EmailHeader{Name: h.Name.ValueStringPointer(), Value: h.Value.ValueStringPointer()})
		}
	}
	return &types.MessageTemplateContentProviderMemberEmail{Value: email}
}

func messageTemplateContentFromAPI(api types.MessageTemplateContentProvider, prior *MessageTemplateContentModel) *MessageTemplateContentModel {
	member, ok := api.(*types.MessageTemplateContentProviderMemberEmail)
	if !ok {
		return prior
	}
	e := member.Value

	email := &EmailMessageTemplateContentModel{Subject: frameworktypes.StringPointerValue(e.Subject)}
	if e.Body != nil {
		email.Body = &EmailMessageTemplateBodyModel{
			Html:      bodyContentFromAPI(e.Body.Html),
			PlainText: bodyContentFromAPI(e.Body.PlainText),
		}
	}

	if len(e.Headers) > 0 {
		email.Headers = make([]EmailHeaderModel, 0, len(e.Headers))
		for _, h := range e.Headers {
			email.Headers = append(email.Headers, EmailHeaderModel{
				Name:  frameworktypes.StringPointerValue(h.Name),
				Value: frameworktypes.StringPointerValue(h.Value),
			})
		}
	} else if prior != nil && prior.Email != nil && prior.Email.Headers != nil {
		// AWS returns [] whether or not headers were set: keep an empty list from config.
		email.Headers = []EmailHeaderModel{}
	}

	return &MessageTemplateContentModel{Email: email}
}

func bodyContentFromAPI(p types.MessageTemplateBodyContentProvider) frameworktypes.String {
	if c, ok := p.(*types.MessageTemplateBodyContentProviderMemberContent); ok {
		return frameworktypes.StringValue(c.Value)
	}
	return frameworktypes.StringNull()
}

func messageTemplateAttributesToAPI(ctx context.Context, m *MessageTemplateDefaultAttributesModel) (*types.MessageTemplateAttributes, diag.Diagnostics) {
	var diags diag.Diagnostics
	if m == nil {
		return nil, diags
	}

	out := &types.MessageTemplateAttributes{}
	if a := m.AgentAttributes; a != nil {
		out.AgentAttributes = &types.AgentAttributes{
			FirstName: knownStringPointer(a.FirstName),
			LastName:  knownStringPointer(a.LastName),
		}
	}

	customer, d := stringMapToGo(ctx, m.CustomerProfileAttributes)
	diags.Append(d...)
	if len(customer) > 0 {
		out.CustomerProfileAttributes = &types.CustomerProfileAttributes{}
		target := reflect.ValueOf(out.CustomerProfileAttributes).Elem()
		for key, value := range customer {
			index, ok := customerProfileFields[key]
			if !ok {
				diags.AddError("Unknown customer profile attribute", fmt.Sprintf("%q is not a customer profile attribute", key))
				continue
			}
			target.Field(index).Set(reflect.ValueOf(aws.String(value)))
		}
	}

	custom, d := stringMapToGo(ctx, m.CustomAttributes)
	diags.Append(d...)
	if len(custom) > 0 {
		out.CustomAttributes = custom
	}

	return out, diags
}

// messageTemplateAttributesFromAPI drops the empty strings and objects AWS pads
// default attributes with, so attributes that were never set stay unset.
func messageTemplateAttributesFromAPI(ctx context.Context, api *types.MessageTemplateAttributes, prior *MessageTemplateDefaultAttributesModel) *MessageTemplateDefaultAttributesModel {
	out := &MessageTemplateDefaultAttributesModel{
		CustomerProfileAttributes: frameworktypes.MapNull(frameworktypes.StringType),
		CustomAttributes:          frameworktypes.MapNull(frameworktypes.StringType),
	}

	if api != nil {
		if a := api.AgentAttributes; a != nil && (aws.ToString(a.FirstName) != "" || aws.ToString(a.LastName) != "") {
			out.AgentAttributes = &MessageTemplateAgentAttributesModel{
				FirstName: nonEmptyString(a.FirstName),
				LastName:  nonEmptyString(a.LastName),
			}
		}

		if c := api.CustomerProfileAttributes; c != nil {
			values := map[string]string{}
			source := reflect.ValueOf(c).Elem()
			for key, index := range customerProfileFields {
				if v, ok := source.Field(index).Interface().(*string); ok && aws.ToString(v) != "" {
					values[key] = *v
				}
			}
			if len(values) > 0 {
				out.CustomerProfileAttributes, _ = frameworktypes.MapValueFrom(ctx, frameworktypes.StringType, values)
			}
		}

		if len(api.CustomAttributes) > 0 {
			out.CustomAttributes, _ = frameworktypes.MapValueFrom(ctx, frameworktypes.StringType, api.CustomAttributes)
		}
	}

	// Keep empty-but-set values from config rather than flipping them to null.
	if prior != nil {
		if out.AgentAttributes == nil && prior.AgentAttributes != nil &&
			prior.AgentAttributes.FirstName.IsNull() && prior.AgentAttributes.LastName.IsNull() {
			out.AgentAttributes = prior.AgentAttributes
		}
		if out.CustomerProfileAttributes.IsNull() && isEmptyKnownMap(prior.CustomerProfileAttributes) {
			out.CustomerProfileAttributes = prior.CustomerProfileAttributes
		}
		if out.CustomAttributes.IsNull() && isEmptyKnownMap(prior.CustomAttributes) {
			out.CustomAttributes = prior.CustomAttributes
		}
	}

	if out.AgentAttributes == nil && out.CustomerProfileAttributes.IsNull() && out.CustomAttributes.IsNull() {
		// Nothing set: `default_attributes = {}` in config stays as it is, otherwise unset.
		if prior != nil && prior.AgentAttributes == nil && prior.CustomerProfileAttributes.IsNull() && prior.CustomAttributes.IsNull() {
			return prior
		}
		return nil
	}
	return out
}

// customerProfileFields maps snake_case keys to the string fields of
// types.CustomerProfileAttributes, so every attribute AWS knows is accepted
// without listing more than fifty fields by hand.
var customerProfileFields = func() map[string]int {
	fields := map[string]int{}
	t := reflect.TypeOf(types.CustomerProfileAttributes{})
	stringPointer := reflect.TypeOf((*string)(nil))
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.IsExported() && f.Type == stringPointer {
			fields[snakeCase(f.Name)] = i
		}
	}
	return fields
}()

func customerProfileAttributeKeys() []string {
	keys := make([]string, 0, len(customerProfileFields))
	for k := range customerProfileFields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// snakeCase turns Go field names such as ProfileARN or Address1 into
// profile_arn and address1.
func snakeCase(name string) string {
	runes := []rune(name)
	var b strings.Builder
	for i, r := range runes {
		if unicode.IsUpper(r) && i > 0 {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				b.WriteRune('_')
			}
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// routingProfileGroupingToAPI builds the grouping. With no routing profiles it
// sends the criteria alone: AWS rejects an empty values list and a grouping
// without criteria, and treats criteria without values as "no grouping".
func routingProfileGroupingToAPI(arns []string) *types.GroupingConfiguration {
	g := &types.GroupingConfiguration{Criteria: aws.String(routingProfileGroupingCriteria)}
	if len(arns) > 0 {
		g.Values = arns
	}
	return g
}

func routingProfileArnsFromGrouping(g *types.GroupingConfiguration) []string {
	if g == nil || aws.ToString(g.Criteria) != routingProfileGroupingCriteria || len(g.Values) == 0 {
		return nil
	}
	return g.Values
}

// messageTemplateAttachmentChanges compares attachments by name and content
// hash: a moved file with the same content is not uploaded again. AWS has no
// update call, so a changed attachment is deleted and uploaded again.
func messageTemplateAttachmentChanges(plan, state []MessageTemplateAttachmentModel, ids map[string]string) ([]string, []MessageTemplateAttachmentModel) {
	key := func(a MessageTemplateAttachmentModel) string {
		return a.Name.ValueString() + "\x00" + a.SourceHash.ValueString()
	}
	planned := map[string]bool{}
	for _, a := range plan {
		planned[key(a)] = true
	}
	existing := map[string]bool{}
	for _, a := range state {
		existing[key(a)] = true
	}

	var deleteIDs []string
	for _, a := range state {
		if !planned[key(a)] {
			if id, ok := ids[a.Name.ValueString()]; ok {
				deleteIDs = append(deleteIDs, id)
			}
		}
	}
	sort.Strings(deleteIDs)

	var create []MessageTemplateAttachmentModel
	for _, a := range sortedAttachments(plan) {
		if !existing[key(a)] {
			create = append(create, a)
		}
	}
	return deleteIDs, create
}

// messageTemplateAttachmentsFromAPI keeps the local source of attachments
// Terraform uploaded and lists the others by name only, so the next plan
// removes attachments added outside Terraform.
func messageTemplateAttachmentsFromAPI(api []types.MessageTemplateAttachment, prior []MessageTemplateAttachmentModel) ([]MessageTemplateAttachmentModel, map[string]string) {
	ids := map[string]string{}
	if len(api) == 0 {
		if prior != nil {
			return []MessageTemplateAttachmentModel{}, ids
		}
		return nil, ids
	}

	byName := map[string]MessageTemplateAttachmentModel{}
	for _, a := range prior {
		byName[a.Name.ValueString()] = a
	}

	out := make([]MessageTemplateAttachmentModel, 0, len(api))
	for _, a := range api {
		name := aws.ToString(a.Name)
		ids[name] = aws.ToString(a.AttachmentId)
		if p, ok := byName[name]; ok {
			out = append(out, p)
			continue
		}
		out = append(out, MessageTemplateAttachmentModel{
			Name:       frameworktypes.StringValue(name),
			Source:     frameworktypes.StringNull(),
			SourceHash: frameworktypes.StringNull(),
		})
	}
	return out, ids
}

// messageTemplateAttachmentBody reads a local file and checks it against
// source_hash, so a stale hash can't hide a changed file.
func messageTemplateAttachmentBody(source, sourceHash string) (string, error) {
	content, err := os.ReadFile(source)
	if err != nil {
		return "", fmt.Errorf("reading attachment %s: %w", source, err)
	}
	sum := sha256.Sum256(content)
	if actual := hex.EncodeToString(sum[:]); !strings.EqualFold(actual, sourceHash) {
		return "", fmt.Errorf("attachment %s: source_hash %q does not match the file's SHA-256 %s; set source_hash = filesha256(source)", source, sourceHash, actual)
	}
	return base64.StdEncoding.EncodeToString(content), nil
}

func sortedAttachments(in []MessageTemplateAttachmentModel) []MessageTemplateAttachmentModel {
	out := append([]MessageTemplateAttachmentModel(nil), in...)
	sort.Slice(out, func(i, j int) bool { return out[i].Name.ValueString() < out[j].Name.ValueString() })
	return out
}

// --- small shared conversions ---------------------------------------------------

func knownStringPointer(v frameworktypes.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return aws.String(v.ValueString())
}

func nonEmptyString(v *string) frameworktypes.String {
	if aws.ToString(v) == "" {
		return frameworktypes.StringNull()
	}
	return frameworktypes.StringValue(*v)
}

func stringSetToSlice(ctx context.Context, v frameworktypes.Set) ([]string, diag.Diagnostics) {
	if v.IsNull() || v.IsUnknown() {
		return nil, nil
	}
	var out []string
	diags := v.ElementsAs(ctx, &out, false)
	sort.Strings(out)
	return out, diags
}

func stringMapToGo(ctx context.Context, v frameworktypes.Map) (map[string]string, diag.Diagnostics) {
	if v.IsNull() || v.IsUnknown() {
		return nil, nil
	}
	out := map[string]string{}
	diags := v.ElementsAs(ctx, &out, false)
	return out, diags
}

func isEmptyKnownSet(v frameworktypes.Set) bool {
	return !v.IsNull() && !v.IsUnknown() && len(v.Elements()) == 0
}

func isEmptyKnownMap(v frameworktypes.Map) bool {
	return !v.IsNull() && !v.IsUnknown() && len(v.Elements()) == 0
}

func isNotFound(err error) bool {
	var notFound *types.ResourceNotFoundException
	return errors.As(err, &notFound)
}

// isMessageTemplatePropagationError matches failures caused by a knowledge base
// or routing profile created moments earlier in the same apply.
func isMessageTemplatePropagationError(err error) bool {
	if isNotFound(err) {
		return true
	}
	var validation *types.ValidationException
	return errors.As(err, &validation) && strings.Contains(strings.ToLower(err.Error()), "routing profile")
}

// isMessageTemplateConflict matches a $LATEST that changed between reading its
// checksum and creating the version, or a version that isn't ready to activate.
func isMessageTemplateConflict(err error) bool {
	var conflict *types.ConflictException
	return errors.As(err, &conflict)
}
