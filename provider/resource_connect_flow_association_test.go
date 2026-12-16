// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAFlowGivenByIdIsTheFlowAwsNamesByArn(t *testing.T) {
	arn := "arn:aws:connect:eu-central-1:123456789012:instance/i-1/contact-flow/f-1"

	for name, scene := range map[string]struct {
		configured string
		same       bool
	}{
		"the arn":          {configured: arn, same: true},
		"the id":           {configured: "f-1", same: true},
		"another flow":     {configured: "f-2", same: false},
		"a partial id":     {configured: "1", same: false},
		"another flow arn": {configured: "arn:aws:connect:eu-central-1:123456789012:instance/i-1/contact-flow/f-2", same: false},
	} {
		if got := sameConnectResource(scene.configured, arn); got != scene.same {
			t.Errorf("%s: sameConnectResource() = %v, want %v", name, got, scene.same)
		}
	}
}

func TestTheIdKeepsTheSlashesOfTheResourceArn(t *testing.T) {
	data := ConnectFlowAssociationResourceModel{
		InstanceID:   types.StringValue("i-1"),
		ResourceType: types.StringValue("OUTBOUND_EMAIL"),
		ResourceID:   types.StringValue("arn:aws:connect:eu-central-1:123456789012:instance/i-1/queue/q-1"),
	}

	if got := flowAssociationID(data); got != "i-1/OUTBOUND_EMAIL/arn:aws:connect:eu-central-1:123456789012:instance/i-1/queue/q-1" {
		t.Errorf("flowAssociationID() = %q", got)
	}
}

func TestAccConnectFlowAssociationResource(t *testing.T) {
	instanceID := os.Getenv("CONNECT_INSTANCE_ID")
	queueArn := os.Getenv("CONNECT_QUEUE_ARN")
	flowArn := os.Getenv("CONNECT_OUTBOUND_WHISPER_FLOW_ARN")
	if os.Getenv("TF_ACC") != "" && (instanceID == "" || queueArn == "" || flowArn == "") {
		t.Skip("needs CONNECT_INSTANCE_ID, CONNECT_QUEUE_ARN and CONNECT_OUTBOUND_WHISPER_FLOW_ARN")
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "connectracer_connect_flow_association" "test" {
  instance_id   = "` + instanceID + `"
  resource_type = "OUTBOUND_EMAIL"
  resource_id   = "` + queueArn + `"
  flow_id       = "` + flowArn + `"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("connectracer_connect_flow_association.test", "flow_id", flowArn),
					resource.TestCheckResourceAttr("connectracer_connect_flow_association.test", "id", instanceID+"/OUTBOUND_EMAIL/"+queueArn),
				),
			},
			{
				ResourceName:      "connectracer_connect_flow_association.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId:     instanceID + "/OUTBOUND_EMAIL/" + queueArn,
			},
		},
	})
}
