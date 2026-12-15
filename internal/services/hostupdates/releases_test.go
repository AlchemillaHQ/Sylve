// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package hostupdates

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	"github.com/alchemillahq/sylve/pkg/pkgmanager"
	"github.com/alchemillahq/sylve/pkg/sylveupdate"
	"github.com/google/uuid"
)

func releaseReadService(t *testing.T) (*Service, *atomic.Int32) {
	t.Helper()
	s := testService(t)
	s.ownership = func(context.Context, *pkgmanager.Client, string) (bool, string, error) {
		return false, "", nil
	}
	metadata := `{"version":"0.3.2","commit":"` + strings.Repeat("b", 40) + `","freebsd":"15.1-RELEASE","builtAt":"2026-10-24T12:00:00Z"}`
	sum := sha256.Sum256([]byte(metadata))
	requests := &atomic.Int32{}
	s.releases.HTTP.Transport = releaseTransport(func(request *http.Request) (*http.Response, error) {
		requests.Add(1)
		body := metadata
		if request.URL.Host == "api.github.com" {
			tag := "tip"
			switch request.URL.Path {
			case "/repos/AlchemillaHQ/Sylve/releases/tags/tip":
			case "/repos/AlchemillaHQ/Sylve/releases/latest":
				tag = "v0.3.2"
			default:
				return nil, errors.New("unexpected_release_request")
			}
			base := "https://github.com/AlchemillaHQ/Sylve/releases/download/" + tag + "/"
			raw, err := json.Marshal(map[string]any{"tag_name": tag, "assets": []map[string]any{
				{"id": 1, "name": "sylve-" + runtime.GOARCH, "browser_download_url": base + "sylve-" + runtime.GOARCH, "digest": "sha256:" + strings.Repeat("2", 64), "size": 123},
				{"id": 2, "name": "sylve-version.json", "browser_download_url": base + "sylve-version.json", "digest": "sha256:" + hex.EncodeToString(sum[:]), "size": len(metadata)},
			}})
			if err != nil {
				return nil, err
			}
			body = string(raw)
		} else if !strings.HasSuffix(request.URL.Path, "/sylve-version.json") {
			return nil, errors.New("unexpected_binary_download")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	return s, requests
}

func TestIncompatibleReleaseRecordsHostUserland(t *testing.T) {
	s, _ := releaseReadService(t)
	current := sylveupdate.Installed{Mode: "standalone", Version: s.version, Commit: s.commit, BuiltAt: s.builtAt, SHA256: s.runningDigest, Path: s.executable}
	s.installed = func(context.Context) sylveupdate.Installed { return current }
	userland := "15.0-RELEASE-p4"
	s.command = func(context.Context, string, ...string) (string, error) { return userland, nil }
	if _, err := s.SetReleaseChannel(t.Context(), "tagged"); err != nil {
		t.Fatal(err)
	}

	view, err := s.CheckRelease(t.Context())
	if err != nil || view.ReleaseError != "sylve_release_requires_newer_freebsd" || view.ReleaseUserland != userland || view.ReleaseAvailable {
		t.Fatalf("release built for a newer FreeBSD did not record the host userland: %+v %v", view, err)
	}
	read, err := s.GetRelease(t.Context())
	if err != nil || read.ReleaseError != view.ReleaseError || read.ReleaseUserland != userland {
		t.Fatalf("release read lost the host userland: %+v %v", read, err)
	}
	state, err := s.state()
	if err != nil {
		t.Fatal(err)
	}
	if raw, err := json.Marshal(View{HostUpdateState: state}); err != nil || !strings.Contains(string(raw), `"releaseUserland":"15.0-RELEASE-p4"`) {
		t.Fatalf("host update view did not expose the host userland: %s %v", raw, err)
	}

	userland = "15.1-RELEASE"
	if view, err = s.CheckRelease(t.Context()); err != nil || view.ReleaseError != "" || view.ReleaseUserland != userland || !view.ReleaseAvailable {
		t.Fatalf("upgraded host was not offered the release: %+v %v", view, err)
	}
	if state, err = s.SetReleaseChannel(t.Context(), "rolling"); err != nil || state.ReleaseUserland != "" {
		t.Fatalf("changing channel kept the previous check's host userland: %+v %v", state, err)
	}
}

func TestCanceledReleaseReadIsNotRecordedAsFailure(t *testing.T) {
	s, _ := releaseReadService(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.releases.HTTP.Transport = releaseTransport(func(request *http.Request) (*http.Response, error) {
		cancel()
		return nil, request.Context().Err()
	})
	if _, err := s.CheckRelease(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled read did not stop: %v", err)
	}
	state, err := s.state()
	if err != nil || state.ReleaseError != "" || state.ReleaseCheckedAt != nil {
		t.Fatalf("canceled read was recorded as a release failure: %+v %v", state, err)
	}
}

// fakeSylveBuild copies the test binary and rewrites its embedded build info,
// which is all a release download verifies.
func fakeSylveBuild(t *testing.T, commit, builtAt string) []byte {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	file, err := elf.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	section := file.Section(".go.buildinfo")
	file.Close()
	data, err := os.ReadFile(self)
	if err != nil || section == nil {
		t.Fatalf("no build info: %v", err)
	}
	info := debug.BuildInfo{Path: "github.com/alchemillahq/sylve/cmd/sylve", Settings: []debug.BuildSetting{
		{Key: "-ldflags", Value: "-X github.com/alchemillahq/sylve/internal/cmd.Commit=" + commit + " -X github.com/alchemillahq/sylve/internal/cmd.BuiltAt=" + builtAt},
		{Key: "GOARCH", Value: runtime.GOARCH}, {Key: "GOOS", Value: "freebsd"}, {Key: "vcs.revision", Value: commit},
	}}
	module := strings.Repeat("\x00", 16) + info.String() + strings.Repeat("\x00", 16)
	blob := binary.AppendUvarint(nil, uint64(len(runtime.Version())))
	blob = append(blob, runtime.Version()...)
	blob = binary.AppendUvarint(blob, uint64(len(module)))
	copy(data[section.Offset+32:section.Offset+section.Size], append(blob, module...))
	return data
}

func releaseApplyService(t *testing.T, version string) (*Service, models.HostUpdateOperation, sylveupdate.Candidate) {
	t.Helper()
	s := testService(t)
	s.standalonePath = s.executable
	s.ownership = func(context.Context, *pkgmanager.Client, string) (bool, string, error) {
		return false, "", nil
	}
	s.restart = func() {}
	commit, builtAt := strings.Repeat("b", 40), "2026-10-24T12:00:00Z"
	s.command = func(_ context.Context, _ string, args ...string) (string, error) {
		if slices.Contains(args, "--version") {
			if version == "" {
				return "", errors.New("exec format error")
			}
			return `{"version":"` + version + `","commit":"` + commit + `","builtAt":"` + builtAt + `"}`, nil
		}
		return "15.1-RELEASE", nil
	}
	build := fakeSylveBuild(t, commit, builtAt)
	sum := sha256.Sum256(build)
	target := sylveupdate.Candidate{Channel: "rolling", Tag: "tip", Version: "0.3.2", Commit: commit, SHA256: hex.EncodeToString(sum[:]), AssetID: 1, Size: int64(len(build)), URL: "https://github.com/AlchemillaHQ/Sylve/releases/download/tip/sylve-" + runtime.GOARCH, FreeBSD: "15.1-RELEASE", BuiltAt: builtAt}
	s.releases.HTTP.Transport = releaseTransport(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() != target.URL {
			return nil, errors.New("unexpected_release_request")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(build))}, nil
	})
	op := models.HostUpdateOperation{UUID: uuid.NewString(), Action: "sylve-apply", PlanID: uuid.NewString()}
	if err := s.DB.Create(&op).Error; err != nil {
		t.Fatal(err)
	}
	plan := models.HostUpdatePlan{ID: op.PlanID, Kind: "sylve", Release: &target, ExecutableHash: s.runningDigest, ExpiresAt: time.Now().Add(time.Hour), AppliedOperationID: &op.ID}
	if err := s.DB.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	s.jobID = op.ID
	return s, op, target
}

func TestSylveApplyRefusesABuildThatDoesNotRun(t *testing.T) {
	for _, version := range []string{"", "0.3.9"} {
		t.Run("version "+version, func(t *testing.T) {
			s, op, _ := releaseApplyService(t, version)
			message, err := s.apply(t.Context(), &op, io.Discard)
			want := map[string]string{"": "release_binary_failed_to_start", "0.3.9": "release_binary_identity_mismatch"}[version]
			if err == nil || code(err) != want || message != nothingInstalled || !errors.As(err, new(notInstalled)) {
				t.Fatalf("a broken build was not refused: %q %v", message, err)
			}
			if digest, err := sylveupdate.FileDigest(s.executable); err != nil || digest != s.runningDigest {
				t.Fatalf("the running executable was replaced: %s %v", digest, err)
			}
			if _, err := os.Stat(s.executable + ".prev"); !os.IsNotExist(err) {
				t.Fatalf("a rollback copy was made for an update that never happened: %v", err)
			}
		})
	}
}

func TestSylveApplyInstallsReleaseAndKeepsPreviousBinary(t *testing.T) {
	s, op, target := releaseApplyService(t, "0.3.2")
	if _, err := s.apply(t.Context(), &op, io.Discard); err != nil {
		t.Fatal(err)
	}
	job, err := s.Job(t.Context(), op.ID)
	if err != nil || job.Phase != "restarting" || job.RestartDigest != target.SHA256 {
		t.Fatalf("release install did not hand over to the restart: %+v %v", job, err)
	}
	if digest, err := sylveupdate.FileDigest(s.executable); err != nil || digest != target.SHA256 {
		t.Fatalf("release was not installed: %s %v", digest, err)
	}
	previous, err := os.Stat(s.executable + ".prev")
	if err != nil || !os.SameFile(previous, s.executableInfo) {
		t.Fatalf("previous binary was not kept as a hard link: %v", err)
	}
}
