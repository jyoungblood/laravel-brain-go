// Package serialization exercises encoding/json field selection used by responses.
package serialization

import "encoding/json"

type Left struct {
	Clash string
	Name  string
	Left  int
}

type Right struct {
	Clash string
	Name  string `json:"Name"`
	Right int
}

type Deep struct{ Left }

type Response struct {
	Deep
	Right
	Left int `json:"Left"`
}

type Ambiguous struct {
	Left
	Right
}

type hidden struct{ Visible int }
type Exported struct {
	hidden
	Private string `json:"-"`
}

type Named struct {
	Left `json:"nested"`
}

type OptionalEmbedding struct{ *Left }
type PointerPayload struct{ Public string }

func (*PointerPayload) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"custom": true})
}

type NamedLikeMarshaler struct{ Public string }

func (NamedLikeMarshaler) MarshalJSON() string { return "not a json.Marshaler" }

type TextPayload struct{ Public string }

func (TextPayload) MarshalText() ([]byte, error) { return []byte("scalar"), nil }
