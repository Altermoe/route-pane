package main

import (
	"testing"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func TestWindowsResources(t *testing.T) {
	info, err := buildVersion("")
	if err != nil {
		t.Fatal(err)
	}
	rs, err := resources("../../web/assets/logo.svg", info)
	if err != nil {
		t.Fatal(err)
	}
	if icon, err := rs.GetIcon(winres.ID(3)); err != nil || icon == nil {
		t.Fatalf("missing Wails window icon: %v", err)
	}
	xml := rs.Get(winres.RT_MANIFEST, winres.ID(1), winres.LCIDDefault)
	m, err := winres.AppManifestFromXML(xml)
	if err != nil {
		t.Fatal(err)
	}
	if m.ExecutionLevel != winres.AsInvoker || m.AutoElevate || m.UIAccess {
		t.Fatal("ordinary startup must inherit the caller's privileges")
	}
	if m.DPIAwareness != winres.DPIPerMonitorV2 || !m.UseCommonControlsV6 {
		t.Fatal("missing per-monitor DPI v2 or Common Controls v6")
	}
	vi, err := version.FromBytes(rs.Get(winres.RT_VERSION, winres.ID(1), winres.LCIDDefault))
	if err != nil {
		t.Fatal(err)
	}
	fields := vi.Table().GetMainTranslation()
	if fields[version.ProductName] != "RoutePane" || fields[version.OriginalFilename] != "RoutePane.exe" ||
		fields[version.LegalCopyright] == "" || fields[version.FileDescription] == "" {
		t.Fatalf("missing Windows product details: %v", fields)
	}
}
