# The flow an agent's email reply from a queue runs, the "Outbound email flow"
# of the queue in the admin website.

resource "aws_connect_contact_flow" "agent_reply" {
  instance_id = "12eac4f3-e7d2-47f2-a2ac-f10753b6146c"
  name        = "Email agent reply"
  type        = "OUTBOUND_WHISPER"
  content = jsonencode({
    Version     = "2019-10-30"
    StartAction = "link-to-case"
    Actions = [
      {
        Identifier = "link-to-case"
        Type       = "GetCaseId"
        Parameters = {
          ContactToSearch   = "Related"
          ContactToLink     = "Current"
          LinkContactToCase = "true"
        }
        Transitions = {
          NextAction = "end"
          Errors     = [{ ErrorType = "NoMatchingError", NextAction = "end" }]
        }
      },
      {
        Identifier  = "end"
        Type        = "EndFlowExecution"
        Parameters  = {}
        Transitions = {}
      },
    ]
  })
}

resource "connectracer_connect_flow_association" "agent_reply" {
  instance_id   = "12eac4f3-e7d2-47f2-a2ac-f10753b6146c"
  resource_type = "OUTBOUND_EMAIL"
  resource_id   = "arn:aws:connect:eu-central-1:123456789012:instance/12eac4f3-e7d2-47f2-a2ac-f10753b6146c/queue/11111111-2222-3333-4444-555555555555"
  flow_id       = aws_connect_contact_flow.agent_reply.arn
}
