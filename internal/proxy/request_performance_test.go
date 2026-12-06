package proxy

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func performanceRequest() *GenerateContentRequest {
	r := &GenerateContentRequest{}
	for i := 0; i < 40; i++ {
		role := "user"
		if i%2 == 1 {
			role = "model"
		}
		r.Contents = append(r.Contents, Content{Role: role, Parts: []Part{{Text: strings.Repeat("Conversation text with code and context. ", 128)}}})
	}
	return r
}

func TestTypedRequestMatchesSerializedTranslation(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, alias := range EffortAliases(aliasConfig()) {
			req := performanceRequest()
			legacy, err := TranslateConfiguredRequest(aliasConfig(), alias.ID, req)
			if err != nil {
				t.Fatal(err)
			}
			var decoded OpenAIRequest
			if err := json.Unmarshal(legacy, &decoded); err != nil {
				t.Fatal(err)
			}
			typed, err := buildConfiguredRequest(aliasConfig(), alias.ID, req)
			if err != nil {
				t.Fatal(err)
			}
			if stream {
				decoded.Stream, typed.Stream = true, true
				decoded.StreamOptions = &OpenAIStreamOptions{IncludeUsage: true}
				typed.StreamOptions = &OpenAIStreamOptions{IncludeUsage: true}
			}
			want, err := json.Marshal(&decoded)
			if err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(typed)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("request changed for %s (stream=%v)", alias.ID, stream)
			}
		}
	}
}

// Compare complete request preparation, including the final HTTP payload.
// Neither benchmark includes network latency or upstream model computation.
func BenchmarkPrepareStreamingRequest(b *testing.B) {
	req := performanceRequest()
	cfg := aliasConfig()
	model := cfg.EffortAliasModels[0] + EffortAliasMarker + "max"
	b.Run("JSONRoundTrip", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			payload, err := TranslateConfiguredRequest(cfg, model, req)
			if err != nil {
				b.Fatal(err)
			}
			var out OpenAIRequest
			if err := json.Unmarshal(payload, &out); err != nil {
				b.Fatal(err)
			}
			out.Stream = true
			out.StreamOptions = &OpenAIStreamOptions{IncludeUsage: true}
			if _, err := json.Marshal(&out); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("TypedRequest", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out, err := buildConfiguredRequest(cfg, model, req)
			if err != nil {
				b.Fatal(err)
			}
			out.Stream = true
			out.StreamOptions = &OpenAIStreamOptions{IncludeUsage: true}
			if _, err := json.Marshal(out); err != nil {
				b.Fatal(err)
			}
		}
	})
}
