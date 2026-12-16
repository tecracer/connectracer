// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/connect"
	"github.com/aws/aws-sdk-go-v2/service/connect/types"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	frameworktypes "github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.Resource = &ConnectFlowAssociationResource{}
var _ resource.ResourceWithImportState = &ConnectFlowAssociationResource{}

func NewConnectFlowAssociationResource() resource.Resource {
	return &ConnectFlowAssociationResource{}
}

type ConnectFlowAssociationResource struct {
	client *connect.Client
}

type ConnectFlowAssociationResourceModel struct {
	ID           frameworktypes.String `tfsdk:"id"`
	InstanceID   frameworktypes.String `tfsdk:"instance_id"`
	ResourceType frameworktypes.String `tfsdk:"resource_type"`
	ResourceID   frameworktypes.String `tfsdk:"resource_id"`
	FlowID       frameworktypes.String `tfsdk:"flow_id"`
}

func (r *ConnectFlowAssociationResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_connect_flow_association"
}

func (r *ConnectFlowAssociationResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resourceTypes := []string{}
	for _, resourceType := range types.FlowAssociationResourceType("").Values() {
		resourceTypes = append(resourceTypes, string(resourceType))
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: "Associates an Amazon Connect flow with a resource, such as the **Outbound email flow** of a queue.\n\n" +
			"The admin website keeps the outbound email flow of a queue as a flow association of type `OUTBOUND_EMAIL`, " +
			"apart from the queue. It is the flow an agent's email reply from that queue runs. " +
			"`OutboundCallerConfig.OutboundFlowId` of the queue is the outbound whisper flow of calls and does not apply to email.",

		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "`instance_id`/`resource_type`/`resource_id`, also the import ID.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"instance_id": schema.StringAttribute{
				MarkdownDescription: "The identifier of the Amazon Connect instance.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"resource_type": schema.StringAttribute{
				MarkdownDescription: "The type of the resource. `OUTBOUND_EMAIL` for the outbound email flow of a queue. One of " +
					"`" + strings.Join(resourceTypes, "`, `") + "`.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.OneOf(resourceTypes...),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"resource_id": schema.StringAttribute{
				MarkdownDescription: "The ARN of the resource, the queue ARN for `OUTBOUND_EMAIL`.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"flow_id": schema.StringAttribute{
				MarkdownDescription: "The ARN of the flow. Changing it associates the new flow in place.",
				Required:            true,
			},
		},
	}
}

func (r *ConnectFlowAssociationResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

	r.client = clients.Connect
}

func (r *ConnectFlowAssociationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data ConnectFlowAssociationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.associate(ctx, data); err != nil {
		resp.Diagnostics.AddError("Error associating Connect flow", err.Error())
		return
	}

	data.ID = frameworktypes.StringValue(flowAssociationID(data))
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ConnectFlowAssociationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data ConnectFlowAssociationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	output, err := r.client.GetFlowAssociation(ctx, &connect.GetFlowAssociationInput{
		InstanceId:   aws.String(data.InstanceID.ValueString()),
		ResourceId:   aws.String(data.ResourceID.ValueString()),
		ResourceType: types.FlowAssociationResourceType(data.ResourceType.ValueString()),
	})
	if isResourceNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading Connect flow association", err.Error())
		return
	}

	associatedFlow := aws.ToString(output.FlowId)
	if !sameConnectResource(data.FlowID.ValueString(), associatedFlow) {
		data.FlowID = frameworktypes.StringValue(associatedFlow)
	}
	data.ID = frameworktypes.StringValue(flowAssociationID(data))
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ConnectFlowAssociationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data ConnectFlowAssociationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.associate(ctx, data); err != nil {
		resp.Diagnostics.AddError("Error associating Connect flow", err.Error())
		return
	}

	data.ID = frameworktypes.StringValue(flowAssociationID(data))
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ConnectFlowAssociationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data ConnectFlowAssociationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	_, err := r.client.DisassociateFlow(ctx, &connect.DisassociateFlowInput{
		InstanceId:   aws.String(data.InstanceID.ValueString()),
		ResourceId:   aws.String(data.ResourceID.ValueString()),
		ResourceType: types.FlowAssociationResourceType(data.ResourceType.ValueString()),
	})
	if err != nil && !isResourceNotFound(err) {
		resp.Diagnostics.AddError("Error disassociating Connect flow", err.Error())
	}
}

func (r *ConnectFlowAssociationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 3)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Expected instance_id/resource_type/resource_id, got: %s", req.ID),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("instance_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_type"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_id"), parts[2])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}

func (r *ConnectFlowAssociationResource) associate(ctx context.Context, data ConnectFlowAssociationResourceModel) error {
	_, err := r.client.AssociateFlow(ctx, &connect.AssociateFlowInput{
		InstanceId:   aws.String(data.InstanceID.ValueString()),
		ResourceId:   aws.String(data.ResourceID.ValueString()),
		ResourceType: types.FlowAssociationResourceType(data.ResourceType.ValueString()),
		FlowId:       aws.String(data.FlowID.ValueString()),
	})
	if err != nil {
		return fmt.Errorf("associate flow %s with %s %s: %w", data.FlowID.ValueString(), data.ResourceType.ValueString(), data.ResourceID.ValueString(), err)
	}
	return nil
}

func flowAssociationID(data ConnectFlowAssociationResourceModel) string {
	return strings.Join([]string{data.InstanceID.ValueString(), data.ResourceType.ValueString(), data.ResourceID.ValueString()}, "/")
}

func sameConnectResource(configured, returned string) bool {
	return configured == returned || strings.HasSuffix(returned, "/"+configured)
}

func isResourceNotFound(err error) bool {
	var notFound *types.ResourceNotFoundException
	return errors.As(err, &notFound)
}
