package feature_test

import (
	"app/tests/feature/testdata/serialization"
	"encoding/json"
	"testing"
)

func TestNativeJSONFieldSelection(t *testing.T) {
	for _, test := range []struct {
		name  string
		value any
		want  string
	}{
		{"nil embedded pointer", serialization.OptionalEmbedding{}, `{}`},
		{"populated embedded pointer", serialization.OptionalEmbedding{Left: &serialization.Left{}}, `{"Clash":"","Name":"","Left":0}`},
		{"value with pointer marshaler", serialization.PointerPayload{}, `{"Public":""}`},
		{"pointer marshaler", &serialization.PointerPayload{}, `{"custom":true}`},
		{"text marshaler", serialization.TextPayload{}, `"scalar"`},
		{"method with wrong signature", serialization.NamedLikeMarshaler{}, `{"Public":""}`},
		{"depth", serialization.Response{}, `{"Clash":"","Name":"","Right":0,"Left":0}`},
		{"ambiguity", serialization.Ambiguous{}, `{"Left":0,"Name":"","Right":0}`},
		{"unexported embedding", serialization.Exported{}, `{"Visible":0}`},
		{"named embedding", serialization.Named{}, `{"nested":{"Clash":"","Name":"","Left":0}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			data, err := json.Marshal(test.value)
			if err != nil || string(data) != test.want {
				t.Fatalf("json=%s err=%v want=%s", data, err, test.want)
			}
		})
	}
}
