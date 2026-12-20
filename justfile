set shell := ["zsh", "-cu"]

root := justfile_directory()
release_dir := root + "/dist"
app_dir := release_dir + "/Kitter.app"
version := `sed -nE 's/.*"version"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/p' mygo.json | head -n 1`
goarch := `go env GOARCH`
dmg := release_dir + "/kitter-" + version + "-" + goarch + ".dmg"

default:
    @just --list

check:
    go vet ./...
    go tool mygo vet .
    go test ./...

build:
    mkdir -p "{{release_dir}}"
    go build -ldflags "-s -w -X main.appVersion={{version}}" -o "{{release_dir}}/kitter-desktop" ./cmd/kitter-desktop
    go build -ldflags "-s -w -X main.Version={{version}}" -o "{{release_dir}}/kitter" ./cmd/kitter

# Regenerate the committed macOS icon with Apple's standalone Icon Composer.
macos-icon:
    "{{root}}/scripts/export-macos-icon.sh"

# Regenerate the committed Windows icon from the original artwork (requires Pillow).
windows-icon:
    python3 "{{root}}/scripts/export-windows-icon.py"

# Build signed macOS .app locally via MyGo (skips DMG and notarization for fast local testing).
app:
    go tool mygo build -platform "darwin/{{goarch}}" -skip-dmg -skip-notarize -o "{{release_dir}}"
    go build -ldflags "-s -w -X main.Version={{version}}" -o "{{release_dir}}/kitter" ./cmd/kitter
    @echo "App ready: {{app_dir}}"

# Build signed macOS .app + DMG (+ update manifest when MYGO_UPDATER_PRIVATE_KEY is set).
package:
    go tool mygo build -platform "darwin/{{goarch}}" -skip-notarize -o "{{release_dir}}"
    go build -ldflags "-s -w -X main.Version={{version}}" -o "{{release_dir}}/kitter" ./cmd/kitter
    @shasum -a 256 "{{dmg}}"
    @echo "Package ready: {{dmg}}"

run: app
    open "{{app_dir}}"

release: check package
    @echo "Release ready: {{dmg}}"
