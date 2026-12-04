//go:build windows

package winroute

import (
	"context"
	"strings"
	"testing"
)

func TestDiagnoseWindowsReportsMissingPrerequisites(t *testing.T) {
	var script string
	report, err := diagnoseWindows(context.Background(), "Free'Turn", func(_ context.Context, got string) ([]byte,error) {
		script = got
		return []byte(`{"administrator":false,"powershell":true,"net_tcpip":false,"interface_present":false,"interface_alias":"Free'Turn","missing_cmdlets":["Find-NetRoute"]}`), nil
	})
	if err != nil { t.Fatal(err) }
	if report.Administrator || report.NetTCPIP || report.Interface { t.Fatalf("unexpected report: %+v", report) }
	if len(report.Notes) != 3 { t.Fatalf("notes=%v, want three warnings", report.Notes) }
	if !strings.Contains(script, "'Free''Turn'") { t.Fatalf("alias was not escaped: %s", script) }
}

func TestDiagnoseWindowsRejectsEmptyAlias(t *testing.T) {
	if _, err := diagnoseWindows(context.Background(), " ", func(context.Context,string)([]byte,error) { return nil,nil }); err == nil {
		t.Fatal("expected empty alias error")
	}
}
