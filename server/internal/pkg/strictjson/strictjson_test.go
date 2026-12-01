package strictjson

import (
	"strings"
	"testing"
)

type inner struct {
	Fit     string `json:"fit"`
	Enlarge bool   `json:"enlarge"`
	Width   *int   `json:"width,omitempty"`
}

type outer struct {
	Format string            `json:"format"`
	Inner  *inner            `json:"inner,omitempty"`
	List   []inner           `json:"list,omitempty"`
	Labels map[string]string `json:"labels,omitempty"`
	Plain  int
	Hidden int `json:"-"`
}

func TestDecode(t *testing.T) {
	for _, tc := range []struct {
		in, err string
	}{
		{`{"format":"a"}`, ""},
		{`{"format":"a","inner":null,"list":null,"labels":null}`, ""},
		{`{"format":"a","inner":{"fit":"x","width":null}}`, ""},
		{`{"format":"a","Plain":1}`, ""},
		{`{"FORMAT":"a"}`, `unknown field "FORMAT"`},
		{`{"format":"a","plain":1}`, `unknown field "plain"`},
		{`{"format":"a","Hidden":1}`, `unknown field "Hidden"`},
		{`{"format":"a","inner":{"Fit":"x"}}`, `unknown field "inner.Fit"`},
		{`{"format":"a","list":[{"fit":"x"},{"FIT":"y"}]}`, `unknown field "list[1].FIT"`},
		{`{"format":null}`, `format cannot be null`},
		{`{"format":"a","inner":{"enlarge":null}}`, `inner.enlarge cannot be null`},
		{`{"format":"a","format":"b"}`, `duplicate field "format"`},
		{`{"format":"a","labels":{"x":"1"}}`, ""},
		{`{"format":"a"} {}`, `unexpected trailing JSON`},
		{`{"format":1}`, `cannot unmarshal`},
		{`[]`, `cannot unmarshal`},
	} {
		var o outer
		err := Decode([]byte(tc.in), &o)
		switch {
		case tc.err == "" && err != nil:
			t.Errorf("%s: %v", tc.in, err)
		case tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)):
			t.Errorf("%s: error %v, want %q", tc.in, err, tc.err)
		}
	}
}
