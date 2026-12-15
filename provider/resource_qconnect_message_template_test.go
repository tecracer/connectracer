// Copyright tecRacer Group 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/qconnect/types"
	frameworktypes "github.com/hashicorp/terraform-plugin-framework/types"
)

// fixtureMessageTemplate mirrors the JSON `aws qconnect get-message-template`
// prints, so the read path is tested against what AWS really returns.
type fixtureMessageTemplate struct {
	MessageTemplateArn string `json:"messageTemplateArn"`
	MessageTemplateID  string `json:"messageTemplateId"`
	KnowledgeBaseArn   string `json:"knowledgeBaseArn"`
	KnowledgeBaseID    string `json:"knowledgeBaseId"`
	Name               string `json:"name"`
	Channel            string `json:"channel"`
	ChannelSubtype     string `json:"channelSubtype"`
	Description        string `json:"description"`
	Language           string `json:"language"`
	Content            struct {
		Email struct {
			Subject string `json:"subject"`
			Body    struct {
				HTML *struct {
					Content string `json:"content"`
				} `json:"html"`
				PlainText *struct {
					Content string `json:"content"`
				} `json:"plainText"`
			} `json:"body"`
			Headers []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"headers"`
		} `json:"email"`
	} `json:"content"`
	GroupingConfiguration struct {
		Criteria string   `json:"criteria"`
		Values   []string `json:"values"`
	} `json:"groupingConfiguration"`
	DefaultAttributes struct {
		AgentAttributes struct {
			FirstName string `json:"firstName"`
			LastName  string `json:"lastName"`
		} `json:"agentAttributes"`
		CustomerProfileAttributes struct {
			FirstName string `json:"firstName"`
			LastName  string `json:"lastName"`
		} `json:"customerProfileAttributes"`
	} `json:"defaultAttributes"`
	AttributeTypes []string          `json:"attributeTypes"`
	Sha256         string            `json:"messageTemplateContentSha256"`
	Tags           map[string]string `json:"tags"`
}

func loadMessageTemplateFixture(t *testing.T) *types.ExtendedMessageTemplateData {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join("..", "testdata", "message_template_get.json"))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	var f fixtureMessageTemplate
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}

	email := types.EmailMessageTemplateContent{
		Subject: aws.String(f.Content.Email.Subject),
		Body:    &types.EmailMessageTemplateContentBody{},
		Headers: []types.EmailHeader{},
	}
	if f.Content.Email.Body.HTML != nil {
		email.Body.Html = &types.MessageTemplateBodyContentProviderMemberContent{Value: f.Content.Email.Body.HTML.Content}
	}
	if f.Content.Email.Body.PlainText != nil {
		email.Body.PlainText = &types.MessageTemplateBodyContentProviderMemberContent{Value: f.Content.Email.Body.PlainText.Content}
	}
	for _, h := range f.Content.Email.Headers {
		email.Headers = append(email.Headers, types.EmailHeader{Name: aws.String(h.Name), Value: aws.String(h.Value)})
	}

	attributeTypes := make([]types.MessageTemplateAttributeType, 0, len(f.AttributeTypes))
	for _, a := range f.AttributeTypes {
		attributeTypes = append(attributeTypes, types.MessageTemplateAttributeType(a))
	}

	return &types.ExtendedMessageTemplateData{
		MessageTemplateArn: aws.String(f.MessageTemplateArn),
		MessageTemplateId:  aws.String(f.MessageTemplateID),
		KnowledgeBaseArn:   aws.String(f.KnowledgeBaseArn),
		KnowledgeBaseId:    aws.String(f.KnowledgeBaseID),
		Name:               aws.String(f.Name),
		Channel:            aws.String(f.Channel),
		ChannelSubtype:     types.ChannelSubtype(f.ChannelSubtype),
		Description:        aws.String(f.Description),
		Language:           aws.String(f.Language),
		Content:            &types.MessageTemplateContentProviderMemberEmail{Value: email},
		GroupingConfiguration: &types.GroupingConfiguration{
			Criteria: aws.String(f.GroupingConfiguration.Criteria),
			Values:   f.GroupingConfiguration.Values,
		},
		DefaultAttributes: &types.MessageTemplateAttributes{
			SystemAttributes: &types.SystemAttributes{
				CustomerEndpoint: &types.SystemEndpointAttributes{},
				SystemEndpoint:   &types.SystemEndpointAttributes{},
			},
			AgentAttributes: &types.AgentAttributes{
				FirstName: aws.String(f.DefaultAttributes.AgentAttributes.FirstName),
				LastName:  aws.String(f.DefaultAttributes.AgentAttributes.LastName),
			},
			CustomerProfileAttributes: &types.CustomerProfileAttributes{
				FirstName: aws.String(f.DefaultAttributes.CustomerProfileAttributes.FirstName),
				LastName:  aws.String(f.DefaultAttributes.CustomerProfileAttributes.LastName),
			},
		},
		AttributeTypes:               attributeTypes,
		MessageTemplateContentSha256: aws.String(f.Sha256),
		Tags:                         f.Tags,
	}
}

func TestMessageTemplateIDRoundTrips(t *testing.T) {
	t.Parallel()

	id := composeMessageTemplateID("kb-1", "tpl-1")

	kb, tpl, err := parseMessageTemplateID(id)
	if err != nil {
		t.Fatalf("parseMessageTemplateID(%q) error: %v", id, err)
	}
	if kb != "kb-1" || tpl != "tpl-1" {
		t.Fatalf("parseMessageTemplateID(%q) = %q, %q", id, kb, tpl)
	}
}

func TestMessageTemplateIDRejectsOtherShapes(t *testing.T) {
	t.Parallel()

	for _, id := range []string{"", "kb-1", "kb-1:", ":tpl-1", "kb-1:tpl-1:$LATEST", "kb-1/tpl-1"} {
		if _, _, err := parseMessageTemplateID(id); err == nil {
			t.Errorf("parseMessageTemplateID(%q) returned no error", id)
		}
	}
}

func TestTheVersionQualifierIsStrippedFromTheArn(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"arn:aws:wisdom:eu-central-1:1:message-template/kb/tpl:$LATEST":         "arn:aws:wisdom:eu-central-1:1:message-template/kb/tpl",
		"arn:aws:wisdom:eu-central-1:1:message-template/kb/tpl:3":               "arn:aws:wisdom:eu-central-1:1:message-template/kb/tpl",
		"arn:aws:wisdom:eu-central-1:1:message-template/kb/tpl:$ACTIVE_VERSION": "arn:aws:wisdom:eu-central-1:1:message-template/kb/tpl",
		"arn:aws:wisdom:eu-central-1:1:message-template/kb/tpl":                 "arn:aws:wisdom:eu-central-1:1:message-template/kb/tpl",
	}
	for in, want := range cases {
		if got := unqualifiedMessageTemplateArn(in); got != want {
			t.Errorf("unqualifiedMessageTemplateArn(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReadingTheAWSSampleGivesTheConfiguredState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	api := loadMessageTemplateFixture(t)

	var model QConnectMessageTemplateResourceModel
	model.Content = &MessageTemplateContentModel{Email: &EmailMessageTemplateContentModel{
		Subject: frameworktypes.StringValue("old"),
		Body:    &EmailMessageTemplateBodyModel{Html: frameworktypes.StringValue("old")},
	}}
	if diags := messageTemplateModelFromAPI(ctx, api, &model); diags.HasError() {
		t.Fatalf("messageTemplateModelFromAPI() diagnostics: %v", diags)
	}

	if got := model.ID.ValueString(); got != "11111111-1111-4111-8111-111111111111:22222222-2222-4222-8222-222222222222" {
		t.Errorf("id = %q", got)
	}
	if got := model.Arn.ValueString(); strings.Contains(got, "$LATEST") {
		t.Errorf("arn = %q, want it without the $LATEST qualifier", got)
	}
	if got := model.LatestVersionArn.ValueString(); !strings.HasSuffix(got, ":$LATEST") {
		t.Errorf("latest_version_arn = %q, want the qualified ARN", got)
	}
	if model.Name.ValueString() != "001 - Wismo Default" || model.Language.ValueString() != "en_US" {
		t.Errorf("name/language = %q/%q", model.Name.ValueString(), model.Language.ValueString())
	}
	email := model.Content.Email
	if !strings.Contains(email.Body.Html.ValueString(), "{{Attributes.Agent.FirstName}}") {
		t.Errorf("html body lost its placeholders: %q", email.Body.Html.ValueString())
	}
	if !email.Body.PlainText.IsNull() {
		t.Errorf("plain_text = %v, want null", email.Body.PlainText)
	}
	if email.Headers != nil {
		t.Errorf("headers = %v, want nil for the empty list AWS returns", email.Headers)
	}
	if model.DefaultAttributes != nil {
		t.Errorf("default_attributes = %+v, want nil: AWS pads it with empty values", model.DefaultAttributes)
	}

	var arns []string
	model.RoutingProfileArns.ElementsAs(ctx, &arns, false)
	if len(arns) != 1 || !strings.Contains(arns[0], "routing-profile/44444444") {
		t.Errorf("routing_profile_arns = %v", arns)
	}
	if !model.Tags.IsNull() {
		t.Errorf("tags = %v, want null for the empty map AWS returns", model.Tags)
	}
	if model.ContentSha256.ValueString() != "e3b2047323cef77847c627998a33b81476e138c716eab0ea3dd5bcd8ae07d5ca" {
		t.Errorf("content_sha256 = %q", model.ContentSha256.ValueString())
	}
}

func TestAnEmptyRoutingProfileListInConfigStaysEmpty(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	api := loadMessageTemplateFixture(t)
	api.GroupingConfiguration = &types.GroupingConfiguration{Criteria: aws.String("RoutingProfileArn")}

	model := QConnectMessageTemplateResourceModel{RoutingProfileArns: frameworktypes.SetValueMust(frameworktypes.StringType, nil)}
	messageTemplateModelFromAPI(ctx, api, &model)
	if model.RoutingProfileArns.IsNull() || len(model.RoutingProfileArns.Elements()) != 0 {
		t.Errorf("routing_profile_arns = %v, want the empty set from config", model.RoutingProfileArns)
	}

	model = QConnectMessageTemplateResourceModel{RoutingProfileArns: frameworktypes.SetNull(frameworktypes.StringType)}
	messageTemplateModelFromAPI(ctx, api, &model)
	if !model.RoutingProfileArns.IsNull() {
		t.Errorf("routing_profile_arns = %v, want null when config has none", model.RoutingProfileArns)
	}
}

func TestAnEmptyHeaderListInConfigStaysEmpty(t *testing.T) {
	t.Parallel()

	prior := &MessageTemplateContentModel{Email: &EmailMessageTemplateContentModel{Headers: []EmailHeaderModel{}}}
	api := &types.MessageTemplateContentProviderMemberEmail{Value: types.EmailMessageTemplateContent{Headers: []types.EmailHeader{}}}

	got := messageTemplateContentFromAPI(api, prior)
	if got.Email.Headers == nil || len(got.Email.Headers) != 0 {
		t.Errorf("headers = %#v, want the empty list from config", got.Email.Headers)
	}
}

func TestContentRoundTripsThroughTheAPI(t *testing.T) {
	t.Parallel()

	model := &MessageTemplateContentModel{Email: &EmailMessageTemplateContentModel{
		Subject: frameworktypes.StringValue("Hello [{{Attributes.Case.case_id}}]"),
		Body: &EmailMessageTemplateBodyModel{
			Html:      frameworktypes.StringValue("<p>Hi</p>"),
			PlainText: frameworktypes.StringValue("Hi"),
		},
		Headers: []EmailHeaderModel{{Name: frameworktypes.StringValue("X-Brand"), Value: frameworktypes.StringValue("a")}},
	}}

	got := messageTemplateContentFromAPI(messageTemplateContentToAPI(model), nil)
	if !reflect.DeepEqual(got, model) {
		t.Errorf("round trip = %+v, want %+v", got.Email, model.Email)
	}
}

func TestDefaultAttributesRoundTripThroughTheAPI(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	customer, _ := frameworktypes.MapValueFrom(ctx, frameworktypes.StringType, map[string]string{"first_name": "Jane", "profile_arn": "arn:x"})
	custom, _ := frameworktypes.MapValueFrom(ctx, frameworktypes.StringType, map[string]string{"brand": "tecRacer"})
	model := &MessageTemplateDefaultAttributesModel{
		AgentAttributes:           &MessageTemplateAgentAttributesModel{FirstName: frameworktypes.StringValue("Max"), LastName: frameworktypes.StringNull()},
		CustomerProfileAttributes: customer,
		CustomAttributes:          custom,
	}

	api, diags := messageTemplateAttributesToAPI(ctx, model)
	if diags.HasError() {
		t.Fatalf("messageTemplateAttributesToAPI() diagnostics: %v", diags)
	}
	if aws.ToString(api.CustomerProfileAttributes.FirstName) != "Jane" || aws.ToString(api.CustomerProfileAttributes.ProfileARN) != "arn:x" {
		t.Errorf("customer profile attributes = %+v", api.CustomerProfileAttributes)
	}

	got := messageTemplateAttributesFromAPI(ctx, api, nil)
	if !reflect.DeepEqual(got, model) {
		t.Errorf("round trip = %+v, want %+v", got, model)
	}
}

func TestEveryCustomerProfileAttributeHasASnakeCaseKey(t *testing.T) {
	t.Parallel()

	keys := customerProfileAttributeKeys()
	for _, want := range []string{"first_name", "last_name", "profile_arn", "address1", "billing_postal_code", "email_address"} {
		found := false
		for _, k := range keys {
			if k == want {
				found = true
			}
		}
		if !found {
			t.Errorf("customerProfileAttributeKeys() lacks %q", want)
		}
	}
	for _, k := range keys {
		if k == "custom" {
			t.Errorf("customerProfileAttributeKeys() must not offer the nested custom map")
		}
	}
}

func TestRoutingProfilesBecomeTheGrouping(t *testing.T) {
	t.Parallel()

	g := routingProfileGroupingToAPI([]string{"arn:rp-1", "arn:rp-2"})
	if aws.ToString(g.Criteria) != "RoutingProfileArn" || !reflect.DeepEqual(g.Values, []string{"arn:rp-1", "arn:rp-2"}) {
		t.Errorf("routingProfileGroupingToAPI() = %+v", g)
	}
	if got := routingProfileArnsFromGrouping(g); !reflect.DeepEqual(got, []string{"arn:rp-1", "arn:rp-2"}) {
		t.Errorf("routingProfileArnsFromGrouping() = %v", got)
	}
	if got := routingProfileArnsFromGrouping(&types.GroupingConfiguration{Criteria: aws.String("Other"), Values: []string{"x"}}); got != nil {
		t.Errorf("routingProfileArnsFromGrouping(other criteria) = %v, want nil", got)
	}
}

// AWS rejects an empty values list ("Member must have length greater than or
// equal to 1") and a grouping without criteria; criteria alone clears it.
func TestNoRoutingProfilesSendTheCriteriaWithoutValues(t *testing.T) {
	t.Parallel()

	for _, arns := range [][]string{nil, {}} {
		g := routingProfileGroupingToAPI(arns)
		if aws.ToString(g.Criteria) != "RoutingProfileArn" || g.Values != nil {
			t.Errorf("routingProfileGroupingToAPI(%#v) = %+v, want the criteria and no values", arns, g)
		}
		if got := routingProfileArnsFromGrouping(g); got != nil {
			t.Errorf("routingProfileArnsFromGrouping(cleared) = %v, want nil", got)
		}
	}
}

func attachment(name, hash string) MessageTemplateAttachmentModel {
	return MessageTemplateAttachmentModel{
		Name:       frameworktypes.StringValue(name),
		Source:     frameworktypes.StringValue("files/" + name),
		SourceHash: frameworktypes.StringValue(hash),
	}
}

func TestOnlyChangedAttachmentsAreReplaced(t *testing.T) {
	t.Parallel()

	state := []MessageTemplateAttachmentModel{attachment("keep.pdf", "h1"), attachment("change.pdf", "h2"), attachment("drop.pdf", "h3")}
	plan := []MessageTemplateAttachmentModel{attachment("keep.pdf", "h1"), attachment("change.pdf", "h2-new"), attachment("add.pdf", "h4")}
	ids := map[string]string{"keep.pdf": "id-keep", "change.pdf": "id-change", "drop.pdf": "id-drop"}

	deleteIDs, create := messageTemplateAttachmentChanges(plan, state, ids)

	if !reflect.DeepEqual(deleteIDs, []string{"id-change", "id-drop"}) {
		t.Errorf("deleteIDs = %v", deleteIDs)
	}
	var names []string
	for _, a := range create {
		names = append(names, a.Name.ValueString())
	}
	if !reflect.DeepEqual(names, []string{"add.pdf", "change.pdf"}) {
		t.Errorf("created = %v", names)
	}
}

func TestAMovedFileWithTheSameContentIsNotUploadedAgain(t *testing.T) {
	t.Parallel()

	state := []MessageTemplateAttachmentModel{attachment("a.pdf", "h1")}
	moved := attachment("a.pdf", "h1")
	moved.Source = frameworktypes.StringValue("elsewhere/a.pdf")

	deleteIDs, create := messageTemplateAttachmentChanges([]MessageTemplateAttachmentModel{moved}, state, map[string]string{"a.pdf": "id-a"})
	if len(deleteIDs) != 0 || len(create) != 0 {
		t.Errorf("changes = %v, %v, want none", deleteIDs, create)
	}
}

func TestAttachmentsReadBackKeepTheirLocalSource(t *testing.T) {
	t.Parallel()

	prior := []MessageTemplateAttachmentModel{attachment("a.pdf", "h1"), attachment("gone.pdf", "h2")}
	api := []types.MessageTemplateAttachment{
		{AttachmentId: aws.String("id-a"), Name: aws.String("a.pdf")},
		{AttachmentId: aws.String("id-x"), Name: aws.String("added-in-console.pdf")},
	}

	got, ids := messageTemplateAttachmentsFromAPI(api, prior)

	if len(got) != 2 || got[0] != prior[0] {
		t.Fatalf("attachments = %+v", got)
	}
	if got[1].Name.ValueString() != "added-in-console.pdf" || !got[1].Source.IsNull() || !got[1].SourceHash.IsNull() {
		t.Errorf("unmanaged attachment = %+v, want name only", got[1])
	}
	if !reflect.DeepEqual(ids, map[string]string{"a.pdf": "id-a", "added-in-console.pdf": "id-x"}) {
		t.Errorf("ids = %v", ids)
	}
}

func TestAnAttachmentIsUploadedOnlyWhenItsHashMatches(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	file := filepath.Join(dir, "terms.pdf")
	content := []byte("%PDF-1.4 sample")
	if err := os.WriteFile(file, content, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(content)

	body, err := messageTemplateAttachmentBody(file, hex.EncodeToString(sum[:]))
	if err != nil {
		t.Fatalf("messageTemplateAttachmentBody() error: %v", err)
	}
	if body != base64.StdEncoding.EncodeToString(content) {
		t.Errorf("body = %q", body)
	}

	if _, err := messageTemplateAttachmentBody(file, "stale"); err == nil || !strings.Contains(err.Error(), "source_hash") {
		t.Errorf("stale hash error = %v, want one naming source_hash", err)
	}
}

func TestContentChangesArePublishedButMetadataChangesAreNot(t *testing.T) {
	t.Parallel()

	base := func() QConnectMessageTemplateResourceModel {
		return QConnectMessageTemplateResourceModel{
			Name:     frameworktypes.StringValue("n"),
			Language: frameworktypes.StringValue("en_US"),
			Content: &MessageTemplateContentModel{Email: &EmailMessageTemplateContentModel{
				Subject: frameworktypes.StringValue("s"),
				Body:    &EmailMessageTemplateBodyModel{Html: frameworktypes.StringValue("<p/>"), PlainText: frameworktypes.StringNull()},
			}},
			RoutingProfileArns: frameworktypes.SetValueMust(frameworktypes.StringType, nil),
			Description:        frameworktypes.StringNull(),
		}
	}

	state := base()
	renamed := base()
	renamed.Name = frameworktypes.StringValue("other")
	edited := base()
	edited.Content.Email.Subject = frameworktypes.StringValue("new subject")

	if c := messageTemplateChangesBetween(renamed, state); !c.metadata || c.content {
		t.Errorf("rename changes = %+v, want metadata only", c)
	}
	if c := messageTemplateChangesBetween(edited, state); c.metadata || !c.content {
		t.Errorf("subject edit changes = %+v, want content only", c)
	}
	if c := messageTemplateChangesBetween(base(), state); c.metadata || c.content {
		t.Errorf("no-op changes = %+v, want none", c)
	}
}

func TestAKnowledgeBaseWithContentIsNotDeletedUnlessForced(t *testing.T) {
	t.Parallel()

	if err := knowledgeBaseDeleteBlocker("kb-1", false, []string{"001 - Wismo Default", "002"}); err == nil ||
		!strings.Contains(err.Error(), "001 - Wismo Default") || !strings.Contains(err.Error(), "force_destroy") {
		t.Errorf("blocker error = %v, want one naming the content and force_destroy", err)
	}
	if err := knowledgeBaseDeleteBlocker("kb-1", true, []string{"001"}); err != nil {
		t.Errorf("forced delete error = %v, want nil", err)
	}
	if err := knowledgeBaseDeleteBlocker("kb-1", false, nil); err != nil {
		t.Errorf("empty knowledge base error = %v, want nil", err)
	}
}
