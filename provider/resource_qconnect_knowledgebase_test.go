// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	qtypes "github.com/aws/aws-sdk-go-v2/service/qconnect/types"
	frameworktypes "github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccQConnectKnowledgeBaseResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: testAccQConnectKnowledgeBaseResourceConfig("test-kb", "CUSTOM", "Test Knowledge Base Description"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("connectracer_qconnect_knowledgebase.test", "name", "test-kb"),
					resource.TestCheckResourceAttr("connectracer_qconnect_knowledgebase.test", "knowledge_base_type", "CUSTOM"),
					resource.TestCheckResourceAttr("connectracer_qconnect_knowledgebase.test", "description", "Test Knowledge Base Description"),
					resource.TestCheckResourceAttrSet("connectracer_qconnect_knowledgebase.test", "id"),
					resource.TestCheckResourceAttrSet("connectracer_qconnect_knowledgebase.test", "knowledge_base_arn"),
					resource.TestCheckResourceAttrSet("connectracer_qconnect_knowledgebase.test", "status"),
				),
			},
			// ImportState testing
			{
				ResourceName:      "connectracer_qconnect_knowledgebase.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update and Read testing (tags only)
			{
				Config: testAccQConnectKnowledgeBaseResourceConfigWithTags("test-kb", "CUSTOM", "Test Knowledge Base Description"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("connectracer_qconnect_knowledgebase.test", "name", "test-kb"),
					resource.TestCheckResourceAttr("connectracer_qconnect_knowledgebase.test", "tags.Environment", "test"),
					resource.TestCheckResourceAttr("connectracer_qconnect_knowledgebase.test", "tags.Team", "platform"),
				),
			},
			// Delete testing automatically occurs in TestCase
		},
	})
}

func TestAccQConnectKnowledgeBaseResourceWithEncryption(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing with encryption
			{
				Config: testAccQConnectKnowledgeBaseResourceConfigWithEncryption("test-kb-encrypted", "CUSTOM"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("connectracer_qconnect_knowledgebase.test", "name", "test-kb-encrypted"),
					resource.TestCheckResourceAttr("connectracer_qconnect_knowledgebase.test", "knowledge_base_type", "CUSTOM"),
					resource.TestCheckResourceAttrSet("connectracer_qconnect_knowledgebase.test", "server_side_encryption_configuration.kms_key_id"),
				),
			},
		},
	})
}

func TestAccQConnectKnowledgeBaseResourceAutoTag(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing - verify AmazonConnectEnabled tag is automatically added
			{
				Config: testAccQConnectKnowledgeBaseResourceConfig("test-kb-autotag", "CUSTOM", "Test Auto Tag"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("connectracer_qconnect_knowledgebase.test", "name", "test-kb-autotag"),
					resource.TestCheckResourceAttr("connectracer_qconnect_knowledgebase.test", "tags.AmazonConnectEnabled", "True"),
				),
			},
			// Verify tag persists with user-provided tags
			{
				Config: testAccQConnectKnowledgeBaseResourceConfigWithTags("test-kb-autotag", "CUSTOM", "Test Auto Tag"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("connectracer_qconnect_knowledgebase.test", "tags.AmazonConnectEnabled", "True"),
					resource.TestCheckResourceAttr("connectracer_qconnect_knowledgebase.test", "tags.Environment", "test"),
					resource.TestCheckResourceAttr("connectracer_qconnect_knowledgebase.test", "tags.Team", "platform"),
				),
			},
		},
	})
}

func testAccQConnectKnowledgeBaseResourceConfig(name, kbType, description string) string {
	return fmt.Sprintf(`
resource "connectracer_qconnect_knowledgebase" "test" {
  name                = %[1]q
  knowledge_base_type = %[2]q
  description         = %[3]q
}
`, name, kbType, description)
}

func testAccQConnectKnowledgeBaseResourceConfigWithTags(name, kbType, description string) string {
	return fmt.Sprintf(`
resource "connectracer_qconnect_knowledgebase" "test" {
  name                = %[1]q
  knowledge_base_type = %[2]q
  description         = %[3]q
  
  tags = {
    Environment = "test"
    Team        = "platform"
  }
}
`, name, kbType, description)
}

func testAccQConnectKnowledgeBaseResourceConfigWithEncryption(name, kbType string) string {
	return fmt.Sprintf(`
resource "connectracer_qconnect_knowledgebase" "test" {
  name                = %[1]q
  knowledge_base_type = %[2]q
  description         = "Knowledge Base with encryption"

  server_side_encryption_configuration {
    kms_key_id = "arn:aws:kms:us-east-1:123456789012:key/12345678-1234-1234-1234-123456789012"
  }
}
`, name, kbType)
}

// Update used to refresh from the prior state, so a tag change was written back
// with the old tags and Terraform failed with "inconsistent result after apply".
func TestAnUpdatedKnowledgeBaseKeepsThePlannedValues(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	newTags, _ := frameworktypes.MapValueFrom(ctx, frameworktypes.StringType, map[string]string{"Team": "platform"})
	plan := QConnectKnowledgeBaseResourceModel{
		ID:                frameworktypes.StringValue("kb-1"),
		Name:              frameworktypes.StringValue("templates"),
		KnowledgeBaseType: frameworktypes.StringValue("MESSAGE_TEMPLATES"),
		Description:       frameworktypes.StringNull(),
		Tags:              newTags,
		TagsAll:           frameworktypes.MapUnknown(frameworktypes.StringType),
		Status:            frameworktypes.StringUnknown(),
		ForceDestroy:      frameworktypes.BoolValue(true),
		KnowledgeBaseArn:  frameworktypes.StringValue("arn:kb-1"),
	}
	refreshed := &qtypes.KnowledgeBaseData{
		KnowledgeBaseId:   aws.String("kb-1"),
		KnowledgeBaseArn:  aws.String("arn:kb-1"),
		Name:              aws.String("templates"),
		KnowledgeBaseType: qtypes.KnowledgeBaseTypeMessageTemplates,
		Status:            qtypes.KnowledgeBaseStatusActive,
		Tags:              map[string]string{"Team": "platform", "AmazonConnectEnabled": "True"},
	}

	got, diags := knowledgeBaseStateAfterUpdate(ctx, plan, refreshed)
	if diags.HasError() {
		t.Fatalf("knowledgeBaseStateAfterUpdate() diagnostics: %v", diags)
	}
	if !got.Tags.Equal(newTags) {
		t.Errorf("tags = %v, want the planned tags", got.Tags)
	}
	if !got.ForceDestroy.ValueBool() {
		t.Errorf("force_destroy = %v, want the planned true", got.ForceDestroy)
	}
	if got.Status.ValueString() != "ACTIVE" {
		t.Errorf("status = %v, want ACTIVE from AWS", got.Status)
	}
	var tagsAll map[string]string
	got.TagsAll.ElementsAs(ctx, &tagsAll, false)
	if tagsAll["AmazonConnectEnabled"] != "True" || tagsAll["Team"] != "platform" {
		t.Errorf("tags_all = %v, want the tags AWS holds", tagsAll)
	}
}
