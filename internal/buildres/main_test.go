package main

import (
	"testing"

	"github.com/tc-hib/winres"
)

func TestWindowsResources(t *testing.T) {
	rs, err := resources("../../web/assets/logo.svg")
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
}
