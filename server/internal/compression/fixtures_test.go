package compression

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
)

// docs/contracts/fixtures/compression-target.json is shared with the Rust
// side (compute/crates/types/tests/compression_target.rs): both must accept
// and reject the same targets.
func TestCompressionTargetFixtures(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/contracts/fixtures/compression-target.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name      string          `json:"name"`
		Input     json.RawMessage `json:"input"`
		Canonical json.RawMessage `json:"canonical"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			got, err := ParseTarget(c.Input)
			if c.Canonical == nil {
				if err == nil {
					t.Fatalf("expected rejection, got %+v", got)
				}
				if !errors.Is(err, ErrInvalidTarget) {
					t.Fatalf("error %v, want ErrInvalidTarget", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			encoded, _ := json.Marshal(got)
			var gotValue, wantValue any
			_ = json.Unmarshal(encoded, &gotValue)
			_ = json.Unmarshal(c.Canonical, &wantValue)
			if !reflect.DeepEqual(gotValue, wantValue) {
				t.Fatalf("canonical mismatch\n got: %s\nwant: %s", encoded, c.Canonical)
			}
		})
	}
}

// The outputs array is parsed with the same exact-key rules.
func TestOutputsKeysAreCaseSensitive(t *testing.T) {
	for _, raw := range []string{
		`[{"OPTIONS":{"format":"avif"}}]`,
		`[{"options":{"format":"avif"},"Name":"a"}]`,
		`[{"options":{"FORMAT":"avif"}}]`,
		`[{"options":{"format":"avif"},"target":{"MAX_BYTES":1000}}]`,
		`[{"options":{"format":"avif"},"name":null}]`,
	} {
		if _, err := ParseOutputsJSON(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted", raw)
		}
	}
	if _, err := ParseOutputsJSON(json.RawMessage(`[{"options":{"format":"avif"},"target":null}]`)); err != nil {
		t.Errorf("null target means no target: %v", err)
	}
}
