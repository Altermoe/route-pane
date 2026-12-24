package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/tc-hib/winres/version"
)

const number = `(0|[1-9][0-9]*)`

var releaseTag = regexp.MustCompile(`^v` + number + `\.` + number + `\.` + number + `(?:-(?:alpha|beta|rc)\.` + number + `)?$`)

func fileVersion(tag string) ([4]uint16, error) {
	var parts [4]uint16
	match := releaseTag.FindStringSubmatch(tag)
	if match == nil {
		return parts, fmt.Errorf("invalid release tag %q: expected vX.Y.Z with optional -alpha.N, -beta.N or -rc.N", tag)
	}
	for i, s := range match[1:] {
		if s == "" {
			continue
		}
		n, err := strconv.ParseUint(s, 10, 16)
		if err != nil {
			return parts, fmt.Errorf("Windows version component %q must fit in 16 bits", s)
		}
		parts[i] = uint16(n)
	}
	return parts, nil
}

func gitOutput(args ...string) (string, error) {
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

func sourceVersion(tag string) (product, comments string, err error) {
	// A source archive may be unpacked inside an unrelated Git checkout.
	const dev = "v0.0.0-dev"
	if _, err := os.Stat(".git"); err != nil {
		if tag == "" && os.IsNotExist(err) {
			return dev, "Development build without Git metadata", nil
		}
		return "", "", fmt.Errorf("cannot read Git metadata: %w", err)
	}
	commit, err := gitOutput("rev-parse", "--verify", "HEAD")
	if err != nil {
		return "", "", err
	}
	status, err := gitOutput("status", "--porcelain=v1", "--untracked-files=normal")
	if err != nil {
		return "", "", err
	}
	comments = "Git commit " + commit
	if tag == "" {
		product = fmt.Sprintf("%s+%.12s", dev, commit)
		if status != "" {
			product += ".dirty"
		}
		return product, comments, nil
	}
	if status != "" {
		return "", "", fmt.Errorf("release builds require a clean Git working tree")
	}
	exact, err := gitOutput("tag", "--list", "--points-at", commit, tag)
	if err != nil {
		return "", "", err
	}
	if exact != tag {
		return "", "", fmt.Errorf("release tag %q must point to HEAD", tag)
	}
	return tag, comments, nil
}

func buildVersion(tag string) (version.Info, error) {
	var info version.Info
	if tag != "" {
		parts, err := fileVersion(tag)
		if err != nil {
			return info, err
		}
		info.FileVersion, info.ProductVersion = parts, parts
	}
	product, comments, err := sourceVersion(tag)
	if err != nil {
		return info, err
	}
	info.Flags.Prerelease = strings.Contains(product, "-")
	v := info.FileVersion
	for key, value := range map[string]string{
		version.ProductName:      "RoutePane",
		version.FileDescription:  "RoutePane - Windows Route Manager",
		version.InternalName:     "RoutePane",
		version.OriginalFilename: "RoutePane.exe",
		version.LegalCopyright:   "Copyright (c) 2026 RoutePane contributors",
		version.FileVersion:      fmt.Sprintf("%d.%d.%d.%d", v[0], v[1], v[2], v[3]),
		version.ProductVersion:   product,
		version.Comments:         comments,
	} {
		if err := info.Set(version.LangDefault, key, value); err != nil {
			return info, err
		}
	}
	return info, nil
}
