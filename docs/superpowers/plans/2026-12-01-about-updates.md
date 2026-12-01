# About and Updates Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add About, signed update download/install/restart, and synchronize the current MyGo project to ushaio/MyGit.

**Architecture:** Reuse mygo.Updater for update transport, verification and installation. Own only UI state and lifecycle integration; use existing kit controls.

**Tech Stack:** Go, MyGo native UI, GitHub Releases.

**Spec:** ../specs/2026-12-01-about-updates-design.md

## Global Constraints

- Only official MyGo UI and existing kit; no new dependencies or compatibility logic.
- Update source is ushaio/MyGit; complete signed archives, deltas disabled.
- Temporary artifacts stay in .tmp; signing key stays outside the repository.

## Review Focus

- Failed requests must not report up-to-date.
- Duplicate actions must not run concurrent installers.
- Late callbacks after window close must not touch closed UI.
- Restart cancellation must not later quit without relaunching.
- Signing configuration must produce real manifests and preserve secrets.

## Task 1: About and update lifecycle

Files: new about.go, about_test.go; settings.go, settings_options.go, localization.go, main.go, quit_confirm.go.

- [x] Add tests for About navigation, update states, failure/retry, duplicate suppression, close cancellation and restart confirmation.
- [x] Run go test . -run 'TestAbout|TestAppUpdate' and observe the missing functionality.
- [x] Implement settings.aboutCategory(), startUpdateCheck(check, dispatch), startUpdateInstall(install, dispatch), closeUpdates(), requestUpdateRestart() with MyGo APIs and existing lifecycle hooks.
- [x] Run focused tests; inspect UI renders at desktop and narrow sizes in both themes.

## Task 2: Signed packaging and delivery

Files: mygo.json, .github/workflows/release.yml, README.md, CHANGELOG.md, .gitignore.

- [x] Generate project-specific signing keys outside Git, configure source/public key and full archive builds.
- [x] Add a tag-triggered draft release workflow and document release/key setup.
- [x] Run go test ./..., go vet ./..., go tool mygo build with the signing key; verify archive and manifest.
- [ ] Review the final change; commit the current project, retain remote history and push the resulting tree to master; verify the remote commit.
