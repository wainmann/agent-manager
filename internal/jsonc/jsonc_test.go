package jsonc

import (
	"encoding/json"
	"testing"
)

func TestStripCommentsKeepsStrings(t *testing.T) {
	in := "{\"a\": \"// not a comment\", /* gone */ \"b\": \"/* kept */\" // gone\n, \"c\": \"\\\"//\"}"
	var got map[string]string
	if err := json.Unmarshal(StripComments([]byte(in)), &got); err != nil {
		t.Fatalf("stripped %q: %v", StripComments([]byte(in)), err)
	}
	if got["a"] != "// not a comment" || got["b"] != "/* kept */" || got["c"] != `"//` {
		t.Fatalf("strings = %v", got)
	}
}

func TestStripTrailingCommasKeepsStrings(t *testing.T) {
	in := "{\"a\": \",]\", \"b\": [\"x\", \"\\\",}\",\n], \"c\": {\"d\": \"y\", },}"
	var got struct {
		A string
		B []string
		C map[string]string
	}
	if err := json.Unmarshal(StripTrailingCommas([]byte(in)), &got); err != nil {
		t.Fatalf("stripped %q: %v", StripTrailingCommas([]byte(in)), err)
	}
	if got.A != ",]" || len(got.B) != 2 || got.B[1] != `",}` || got.C["d"] != "y" {
		t.Fatalf("values = %+v", got)
	}
}
