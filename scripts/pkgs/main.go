// Command pkgs writes the package-manager files of a release from the archives in dist/:
// the npm packages (one wrapper plus one package per platform with the binary inside), the Scoop
// manifest and the winget manifests. It only writes files, it never publishes anything.
//
//	pkgs <dist-dir> <version without v>
//
// The output goes to <dist-dir>/pkg/{npm,scoop,winget}.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	repo      = "MarkDev82/limitly"
	npmMain   = "@mkdev82/limitly"
	npmScope  = "@mkdev82"
	home      = "https://limitly.markelicedo.site"
	shortDesc = "Terminal panel with the usage limits, reset timers, tokens and history of Claude Code, Codex, Antigravity, Grok and GitHub Copilot."
)

// platform is one build: Go's names, Node's names and the archive that holds the binary.
type platform struct{ goos, goarch, nodeOS, nodeCPU string }

var platforms = []platform{
	{"windows", "amd64", "win32", "x64"}, {"windows", "arm64", "win32", "arm64"},
	{"linux", "amd64", "linux", "x64"}, {"linux", "arm64", "linux", "arm64"},
	{"darwin", "amd64", "darwin", "x64"}, {"darwin", "arm64", "darwin", "arm64"},
}

func (p platform) archive(ver string) string {
	ext := ".tar.gz"
	if p.goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("limitly_%s_%s_%s%s", ver, p.goos, p.goarch, ext)
}

func (p platform) exe() string {
	if p.goos == "windows" {
		return "limitly.exe"
	}
	return "limitly"
}

func (p platform) npmName() string { return npmScope + "/limitly-" + p.nodeOS + "-" + p.nodeCPU }

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: pkgs <dist-dir> <version without v>")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "pkgs:", err)
		os.Exit(1)
	}
}

func run(dist, ver string) error {
	if strings.HasPrefix(ver, "v") {
		return fmt.Errorf("give the version without the v (got %q)", ver)
	}
	sums, err := readSums(filepath.Join(dist, "checksums.txt"))
	if err != nil {
		return err
	}
	out := filepath.Join(dist, "pkg")
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	if err := npmPackages(dist, out, ver); err != nil {
		return err
	}
	if err := scoop(out, ver, sums); err != nil {
		return err
	}
	return winget(out, ver, sums)
}

func readSums(path string) (map[string]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) == 2 {
			m[f[1]] = f[0]
		}
	}
	return m, nil
}

func write(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, mode)
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return write(path, append(b, '\n'), 0o644)
}

// binaryFrom pulls the executable out of a release archive.
func binaryFrom(archive, name string) ([]byte, error) {
	raw, err := os.ReadFile(archive)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(archive, ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			if f.Name == name {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return io.ReadAll(rc)
			}
		}
		return nil, fmt.Errorf("%s not found in %s", name, archive)
	}
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("%s not found in %s", name, archive)
		}
		if err != nil {
			return nil, err
		}
		if h.Name == name {
			return io.ReadAll(tr)
		}
	}
}

const launcher = `#!/usr/bin/env node
"use strict";
// Runs the limitly binary that came with the package of this platform.
const { spawnSync } = require("child_process");
const fs = require("fs");
const path = require("path");

const key = process.platform + "-" + process.arch;
let bin;
try {
  const dir = path.dirname(require.resolve("@mkdev82/limitly-" + key + "/package.json"));
  bin = path.join(dir, process.platform === "win32" ? "limitly.exe" : "limitly");
} catch (e) {
  console.error("limitly: there is no build for " + key + ".");
  console.error("Download one from https://github.com/MarkDev82/limitly/releases or run: go install github.com/MarkDev82/limitly/cmd/limitly@latest");
  process.exit(1);
}
if (process.platform !== "win32") {
  try { fs.chmodSync(bin, 0o755); } catch (e) { /* read-only install: it may already be executable */ }
}
const r = spawnSync(bin, process.argv.slice(2), { stdio: "inherit" });
if (r.error) {
  console.error("limitly: " + r.error.message);
  process.exit(1);
}
process.exit(r.status === null ? 1 : r.status);
`

func npmPackages(dist, out, ver string) error {
	root := filepath.Join(out, "npm")
	opt := map[string]string{}
	for _, p := range platforms {
		bin, err := binaryFrom(filepath.Join(dist, p.archive(ver)), p.exe())
		if err != nil {
			return err
		}
		dir := filepath.Join(root, "limitly-"+p.nodeOS+"-"+p.nodeCPU)
		if err := write(filepath.Join(dir, p.exe()), bin, 0o755); err != nil {
			return err
		}
		if err := writeJSON(filepath.Join(dir, "package.json"), map[string]any{
			"name": p.npmName(), "version": ver, "description": "The " + p.nodeOS + " " + p.nodeCPU + " binary of limitly. Install @mkdev82/limitly instead.",
			"license": "MIT", "os": []string{p.nodeOS}, "cpu": []string{p.nodeCPU}, "files": []string{p.exe()},
			"repository": map[string]string{"type": "git", "url": "git+https://github.com/" + repo + ".git"}, "homepage": home,
			"publishConfig": map[string]string{"access": "public"},
		}); err != nil {
			return err
		}
		opt[p.npmName()] = ver
	}
	dir := filepath.Join(root, "limitly")
	if err := write(filepath.Join(dir, "bin", "limitly.js"), []byte(launcher), 0o755); err != nil {
		return err
	}
	for _, f := range []string{"LICENSE", "README.md"} {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		if err := write(filepath.Join(dir, f), b, 0o644); err != nil {
			return err
		}
	}
	return writeJSON(filepath.Join(dir, "package.json"), map[string]any{
		"name": npmMain, "version": ver, "description": shortDesc, "license": "MIT",
		"bin":                  map[string]string{"limitly": "bin/limitly.js"},
		"files":                []string{"bin", "LICENSE", "README.md"},
		"optionalDependencies": opt,
		"engines":              map[string]string{"node": ">=16"},
		"keywords":             []string{"tui", "terminal", "cli", "claude-code", "codex", "github-copilot", "grok", "antigravity", "ai", "rate-limits", "usage", "token-usage"},
		"repository":           map[string]string{"type": "git", "url": "git+https://github.com/" + repo + ".git"},
		"homepage":             home, "bugs": map[string]string{"url": "https://github.com/" + repo + "/issues"},
	})
}

func releaseURL(ver, name string) string {
	return "https://github.com/" + repo + "/releases/download/v" + ver + "/" + name
}

func scoop(out, ver string, sums map[string]string) error {
	arch := map[string]any{}
	for _, p := range platforms {
		if p.goos != "windows" {
			continue
		}
		name := p.archive(ver)
		key := "64bit"
		if p.goarch == "arm64" {
			key = "arm64"
		}
		sum, ok := sums[name]
		if !ok {
			return fmt.Errorf("no checksum for %s", name)
		}
		arch[key] = map[string]string{"url": releaseURL(ver, name), "hash": sum}
	}
	return writeJSON(filepath.Join(out, "scoop", "limitly.json"), map[string]any{
		"version": ver, "description": shortDesc, "homepage": home, "license": "MIT",
		"architecture": arch, "bin": "limitly.exe",
		"checkver": "github",
		"autoupdate": map[string]any{"architecture": map[string]any{
			"64bit": map[string]string{"url": "https://github.com/" + repo + "/releases/download/v$version/limitly_$version_windows_amd64.zip"},
			"arm64": map[string]string{"url": "https://github.com/" + repo + "/releases/download/v$version/limitly_$version_windows_arm64.zip"},
		}, "hash": map[string]string{"url": "https://github.com/" + repo + "/releases/download/v$version/checksums.txt", "regex": "$sha256\\s+$basename"}},
	})
}

func winget(out, ver string, sums map[string]string) error {
	dir := filepath.Join(out, "winget", "manifests", "m", "MarkDev82", "limitly", ver)
	const schema = "https://aka.ms/winget-manifest.%s.1.6.0.schema.json"
	head := func(kind string) string {
		return fmt.Sprintf("# yaml-language-server: $schema="+schema+"\n\nPackageIdentifier: MarkDev82.limitly\nPackageVersion: %s\n", kind, ver)
	}
	if err := write(filepath.Join(dir, "MarkDev82.limitly.yaml"), []byte(head("version")+"DefaultLocale: en-US\nManifestType: version\nManifestVersion: 1.6.0\n"), 0o644); err != nil {
		return err
	}
	var inst strings.Builder
	inst.WriteString(head("installer"))
	inst.WriteString("InstallerType: zip\nNestedInstallerType: portable\nNestedInstallerFiles:\n- RelativeFilePath: limitly.exe\n  PortableCommandAlias: limitly\nInstallModes:\n- silent\nReleaseDate: " + time.Now().UTC().Format("2006-01-02") + "\nInstallers:\n")
	for _, p := range platforms {
		if p.goos != "windows" {
			continue
		}
		name := p.archive(ver)
		sum, ok := sums[name]
		if !ok {
			return fmt.Errorf("no checksum for %s", name)
		}
		a := "x64"
		if p.goarch == "arm64" {
			a = "arm64"
		}
		fmt.Fprintf(&inst, "- Architecture: %s\n  InstallerUrl: %s\n  InstallerSha256: %s\n", a, releaseURL(ver, name), strings.ToUpper(sum))
	}
	inst.WriteString("ManifestType: installer\nManifestVersion: 1.6.0\n")
	if err := write(filepath.Join(dir, "MarkDev82.limitly.installer.yaml"), []byte(inst.String()), 0o644); err != nil {
		return err
	}
	loc := head("defaultLocale") + "PackageLocale: en-US\nPublisher: MarkDev82\nPublisherUrl: https://github.com/MarkDev82\nPackageName: limitly\nPackageUrl: " + home + "\nLicense: MIT\nLicenseUrl: https://github.com/" + repo + "/blob/main/LICENSE\nShortDescription: " + shortDesc + "\nTags:\n- tui\n- terminal\n- cli\n- claude-code\n- codex\n- github-copilot\n- grok\n- ai\n- rate-limits\nManifestType: defaultLocale\nManifestVersion: 1.6.0\n"
	return write(filepath.Join(dir, "MarkDev82.limitly.locale.en-US.yaml"), []byte(loc), 0o644)
}
