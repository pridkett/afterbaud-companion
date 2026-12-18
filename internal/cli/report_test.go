package cli

import (
	"bytes"
	"strings"
	"testing"

	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/report"
)

func TestReportLocalPolicy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := profile.Profile{Endpoint: "https://example.invalid/mcp", BoardID: "north", AccountID: "one", KeyRef: "env:UNSET", Games: []string{"pit"}}
	if err := profile.Create("default", p); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	for _, input := range []string{
		`{"game":"pit","status":"blocked","summary":"CANARY"}`,
		`{"game":"pit","status":"blocked","problems":[{"observed":"CANARY"}]}`,
		`{"game":"pit","status":"blocked","model":"CANARY@example.invalid"}`,
		`{"game":"pit","status":"blocked","harness":"Bearer CANARY"}`,
		`{"game":"pit","status":"blocked","model":"sk-CANARY"}`,
		`{"game":"pit","status":"blocked"} {}`,
		`{"game":"other","status":"blocked"}`,
	} {
		err := manageReport(t.Context(), []string{"preview", "-id", "v1"}, strings.NewReader(input), &out)
		if err == nil || strings.Contains(err.Error(), "CANARY") || out.Len() != 0 {
			t.Fatal("unsafe CLI")
		}
	}
	input := `{"game":"pit","status":"blocked","day":"2026-12-17","turns_remaining":0}`
	if err := manageReport(t.Context(), []string{"preview", "-id", "v1", "-remaining", "0"}, strings.NewReader(input), &out); err != nil || !strings.Contains(out.String(), `"pending": 1`) {
		t.Fatal(out.String(), err)
	}
	if _, policy, err := report.Load(p, "v1"); err != nil || policy != report.Preview {
		t.Fatal(policy, err)
	}
	out.Reset()
	if err := manageReport(t.Context(), []string{"show", "-id", "v1"}, nil, &out); err != nil || !strings.Contains(out.String(), `"turns_remaining": 0`) {
		t.Fatal(out.String(), err)
	}
	if err := run(t.Context(), []string{"report", "file", "-id", "v1"}); err != nil {
		t.Fatal(err)
	}
	if _, policy, err := report.Load(p, "v1"); err != nil || policy != report.File {
		t.Fatal(policy, err)
	}
}
