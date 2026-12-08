package llm

import "testing"

func TestParseModelList(t *testing.T) {
	body := []byte(`{
		"data": [
			{"id": "gpt-5.2"},
			{"id": "claude-sonnet-4.5", "display_name": "Claude Sonnet 4.5", "max_input_tokens": 200000, "max_tokens": 64000},
			{"id": "gateway-model", "name": "Gateway Model", "context_length": 128000, "top_provider": {"max_completion_tokens": 32000}},
			{"id": "gpt-5.2"}
		]
	}`)
	models, err := ParseModelList(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 3 {
		t.Fatalf("models %d, want 3 after the duplicate is dropped", len(models))
	}
	if got := models[0]; got.Name != "gpt-5.2" || got.Context != 0 || len(got.Efforts) != 3 {
		t.Fatalf("bare model %+v", got)
	}
	if got := models[1]; got.Name != "Claude Sonnet 4.5" || got.Context != 200000 || got.Output != 64000 {
		t.Fatalf("anthropic model %+v", got)
	}
	if got := models[2]; got.Name != "Gateway Model" || got.Context != 128000 || got.Output != 32000 {
		t.Fatalf("gateway model %+v", got)
	}
}

func TestParseModelListInvalid(t *testing.T) {
	if _, err := ParseModelList([]byte(`not json`)); err == nil {
		t.Fatal("invalid response parsed")
	}
}
