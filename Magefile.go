//go:build mage

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/magefile/mage/mg"
	"github.com/magefile/mage/sh"

	"github.com/boden/grafana-artwork-panel/internal/release"
)

var Default = Build

// Build compiles the backend using Grafana's required platform-suffixed name.
func Build() error {
	return buildBackend(release.Target{GOOS: runtime.GOOS, GOARCH: runtime.GOARCH})
}

// Test runs all offline backend tests.
func Test() error {
	return sh.RunV("go", "test", "./cmd/...", "./data/...", "./internal/...", "./pkg/...", "./tests/soak")
}

// Check runs vet and the backend test suite.
func Check() error {
	mg.Deps(Test)
	return sh.RunV("go", "vet", "./cmd/...", "./data/...", "./internal/...", "./pkg/...", "./tests/soak")
}

// BuildAll creates Linux, Windows and macOS release binaries.
func BuildAll() error {
	for _, target := range []release.Target{
		{GOOS: "linux", GOARCH: "amd64"},
		{GOOS: "linux", GOARCH: "arm64"},
		{GOOS: "windows", GOARCH: "amd64"},
		{GOOS: "darwin", GOARCH: "amd64"},
		{GOOS: "darwin", GOARCH: "arm64"},
	} {
		if err := buildBackend(target); err != nil {
			return err
		}
	}
	return nil
}

// Soak runs the bounded accelerated backend soak harness.
func Soak() error {
	return sh.RunV("go", "test", "./tests/soak", "-run", "TestAcceleratedBackendSoak", "-count=1", "-v", "-timeout", "30s")
}

// LiveSmoke performs opt-in, rate-limited requests against all five museum APIs and image hosts.
// It is intentionally separate from the offline Test and Check targets.
func LiveSmoke() error {
	return sh.RunV("go", "run", "./cmd/live-smoke", "-live")
}

// Package creates and validates reproducible Linux and Windows amd64 unsigned ZIPs.
func Package() error {
	for _, target := range []release.Target{release.LinuxAMD64, release.WindowsAMD64} {
		if err := buildBackend(target); err != nil {
			return err
		}
		archive, checksum, err := release.CreateFor(".", target)
		if err != nil {
			return err
		}
		fmt.Printf("Created %s\nSHA256 %s\n", archive, checksum)
	}
	return nil
}

// Release rebuilds the frontend, then creates the reproducible internal unsigned ZIP.
func Release() error {
	if err := sh.RunV("yarn", "build"); err != nil {
		return err
	}
	return Package()
}

func buildBackend(target release.Target) error {
	if err := os.MkdirAll("dist", 0o755); err != nil {
		return err
	}
	env := map[string]string{"CGO_ENABLED": "0", "GOOS": target.GOOS, "GOARCH": target.GOARCH}
	return sh.RunWithV(env, "go", "build", "-buildvcs=false", "-trimpath", "-ldflags", "-s -w -buildid=", "-o", filepath.Join("dist", target.BinaryName()), "./cmd/artwork-backend")
}
