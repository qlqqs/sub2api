package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func marshalMessageWire(t *testing.T, value any) gjson.Result {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return gjson.ParseBytes(raw)
}

func TestMessageContentWireConsistent(t *testing.T) {
	for _, tc := range []struct {
		name string
		part ResponsesContentPart
		want string
	}{
		{"empty", ResponsesContentPart{Type: "output_text"}, `{"type":"output_text","text":"","annotations":[],"logprobs":[]}`},
		{"citation", ResponsesContentPart{Type: "output_text", Text: "result", Annotations: []ResponsesAnnotation{
			{Type: "url_citation", URL: "https://example.org", Title: "Source", StartIndex: 0, EndIndex: 6},
		}}, `{"type":"output_text","text":"result","annotations":[{"type":"url_citation","url":"https://example.org","title":"Source","start_index":0,"end_index":6}],"logprobs":[]}`},
		{"refusal", ResponsesContentPart{Type: "refusal", Refusal: "Cannot provide this."}, `{"type":"refusal","refusal":"Cannot provide this."}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			part := tc.part
			item := ResponsesOutput{Type: "message", ID: "msg_1", Role: "assistant", Status: "completed", Content: []ResponsesContentPart{part}}
			response := ResponsesResponse{ID: "resp_1", Object: "response", Status: "completed", Model: "public-alias", Output: []ResponsesOutput{item}}
			completed := marshalMessageWire(t, ResponsesStreamEvent{Type: "response.completed", Response: &response}).Get("response")
			buffered := marshalMessageWire(t, response)
			require.Equal(t, "public-alias", buffered.Get("model").String())
			require.JSONEq(t, buffered.Raw, completed.Raw)
			parts := []gjson.Result{
				marshalMessageWire(t, ResponsesStreamEvent{Type: "response.content_part.added", Part: &part}).Get("part"),
				marshalMessageWire(t, ResponsesStreamEvent{Type: "response.content_part.done", Part: &part}).Get("part"),
				marshalMessageWire(t, ResponsesStreamEvent{Type: "response.output_item.done", Item: &item}).Get("item.content.0"),
				completed.Get("output.0.content.0"),
				buffered.Get("output.0.content.0"),
			}
			for _, encoded := range parts {
				require.JSONEq(t, tc.want, encoded.Raw)
			}
		})
	}
}

func TestEmptyMessageContentArray(t *testing.T) {
	item := marshalMessageWire(t, ResponsesOutput{Type: "message", ID: "msg_1", Role: "assistant"})
	require.Equal(t, "[]", item.Get("content").Raw)
}
