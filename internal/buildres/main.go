// Command buildres generates the Windows resources linked into RoutePane.
// Run go run ./internal/buildres from the project root before go build.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"log"
	"os"
	"runtime"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func main() {
	log.SetFlags(0)
	tag := flag.String("release-tag", "", "exact release tag at HEAD (default: development build)")
	flag.Parse()
	info, err := buildVersion(*tag)
	if err != nil {
		log.Fatal(err)
	}
	rs, err := resources("web/assets/logo.svg", info)
	if err != nil {
		log.Fatal(err)
	}
	name := "rsrc_windows_" + runtime.GOARCH + ".syso"
	var obj bytes.Buffer
	if err := rs.WriteObject(&obj, winres.Arch(runtime.GOARCH)); err != nil {
		log.Fatalf("generate %s: %v", name, err)
	}
	if err := os.WriteFile(name, obj.Bytes(), 0644); err != nil {
		log.Fatal(err)
	}
}

func resources(logo string, info version.Info) (*winres.ResourceSet, error) {
	svg, err := oksvg.ReadIcon(logo, oksvg.StrictErrorMode)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", logo, err)
	}
	if svg.ViewBox.W <= 0 || svg.ViewBox.W != svg.ViewBox.H {
		return nil, fmt.Errorf("%s needs a non-empty square viewBox", logo)
	}
	const size = 512
	svg.SetTarget(0, 0, size, size)
	// oksvg scales coordinates but keeps uniform stroke widths in pixels.
	for i := range svg.SVGPaths {
		svg.SVGPaths[i].LineWidth *= size / svg.ViewBox.W
	}
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	scan := rasterx.NewScannerGV(size, size, img, img.Bounds())
	svg.Draw(rasterx.NewDasher(size, size, scan), 1)
	icon, err := winres.NewIconFromResizedImage(img, nil)
	if err != nil {
		return nil, fmt.Errorf("encode application icon: %w", err)
	}
	var rs winres.ResourceSet
	rs.SetVersionInfo(info)
	// Wails v3 looks up the window icon by group ID 3.
	if err := rs.SetIcon(winres.RT_ICON, icon); err != nil {
		return nil, fmt.Errorf("set application icon: %w", err)
	}
	rs.SetManifest(winres.AppManifest{
		ExecutionLevel:      winres.AsInvoker,
		DPIAwareness:        winres.DPIPerMonitorV2,
		UseCommonControlsV6: true,
	})
	return &rs, nil
}
