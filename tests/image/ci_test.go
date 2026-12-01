package image_test

import (
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type workflowDefinition struct {
	On          map[string]any    `yaml:"on"`
	Permissions map[string]string `yaml:"permissions"`
	Jobs        map[string]struct {
		If          string            `yaml:"if"`
		Needs       []string          `yaml:"needs"`
		Uses        string            `yaml:"uses"`
		Environment string            `yaml:"environment"`
		Permissions map[string]string `yaml:"permissions"`
		Steps       []struct {
			Uses string            `yaml:"uses"`
			Run  string            `yaml:"run"`
			With map[string]string `yaml:"with"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func readWorkflow(t *testing.T, name string) workflowDefinition {
	t.Helper()
	var workflow workflowDefinition
	if err := yaml.Unmarshal([]byte(repositoryFile(t, ".github/workflows/"+name)), &workflow); err != nil {
		t.Fatal(err)
	}
	return workflow
}

func TestCIValidatesGoAndOfflineLinuxImagesWithoutPublication(t *testing.T) {
	workflow := readWorkflow(t, "ci.yml")
	for _, event := range []string{"push", "pull_request", "workflow_call"} {
		if _, exists := workflow.On[event]; !exists {
			t.Errorf("CI must support %s", event)
		}
	}
	if len(workflow.Permissions) != 1 || workflow.Permissions["contents"] != "read" {
		t.Fatal("CI must have only contents: read")
	}
	var commands strings.Builder
	for _, job := range workflow.Jobs {
		for permission, access := range job.Permissions {
			if access == "write" {
				t.Errorf("CI must not write %s", permission)
			}
		}
		for _, step := range job.Steps {
			if strings.Contains(step.Uses, "login-action") || step.With["push"] == "true" {
				t.Fatal("CI must not log in or publish")
			}
			if step.Uses != "" && !regexp.MustCompile(`@[a-f0-9]{40}$`).MatchString(step.Uses) {
				t.Errorf("action must be pinned to a complete commit: %s", step.Uses)
			}
			commands.WriteString(step.Run + "\n")
		}
	}
	for _, command := range []string{"make check", "make workflow-check", "make image-multi", "make image-acceptance-multi"} {
		if !strings.Contains(commands.String(), command) {
			t.Errorf("CI must invoke project entrypoint %q", command)
		}
	}
}

func TestReleaseRequiresValidatedManualTagAndKeepsCredentialsOutOfBuilds(t *testing.T) {
	workflow := readWorkflow(t, "release.yml")
	if len(workflow.On) != 1 {
		t.Fatal("release must have only an explicit manual trigger")
	}
	if _, exists := workflow.On["workflow_dispatch"]; !exists {
		t.Fatal("release must require workflow_dispatch")
	}
	if len(workflow.Permissions) != 1 || workflow.Permissions["contents"] != "read" {
		t.Fatal("release defaults must remain read-only")
	}
	validation := workflow.Jobs["validate"]
	if validation.Uses != "./.github/workflows/ci.yml" {
		t.Fatal("release must reuse CI validation of the same checked-out commit")
	}
	publish := workflow.Jobs["publish"]
	if strings.Join(publish.Needs, ",") != "validate" || publish.Environment != "release" ||
		!strings.Contains(publish.If, "github.ref_type == 'tag'") ||
		!strings.Contains(publish.If, "refs/tags/v") {
		t.Fatal("publication requires successful validation, a version tag, and release environment")
	}
	if len(publish.Permissions) != 2 || publish.Permissions["contents"] != "read" || publish.Permissions["packages"] != "write" {
		t.Fatal("only the publishing job needs packages: write")
	}
	var foundBuild, foundTags bool
	for name, job := range workflow.Jobs {
		if name != "publish" && job.Permissions["packages"] == "write" {
			t.Fatal("validation must not receive package write access")
		}
		for _, step := range job.Steps {
			if step.Uses != "" && !regexp.MustCompile(`@[a-f0-9]{40}$`).MatchString(step.Uses) {
				t.Errorf("action must be pinned to a complete commit: %s", step.Uses)
			}
			if strings.Contains(step.Uses, "docker/metadata-action@") {
				foundTags = true
				if step.With["flavor"] != "latest=true" ||
					strings.Join(strings.Fields(step.With["tags"]), "\n") != "type=semver,pattern={{version}}\ntype=ref,event=tag" {
					t.Fatal("release must publish latest and version tags without SHA tags")
				}
			}
			if !strings.Contains(step.Uses, "docker/build-push-action@") {
				continue
			}
			foundBuild = true
			if step.With["context"] != "." || step.With["file"] != "./Dockerfile" || step.With["push"] != "true" ||
				step.With["platforms"] != "linux/amd64,linux/arm64,linux/arm/v7" ||
				step.With["provenance"] != "mode=max" ||
				!strings.HasPrefix(step.With["sbom"], "generator=docker/buildkit-syft-scanner:1.13.0@sha256:") {
				t.Fatal("publication must use the project Dockerfile, all three platforms, and pinned attestations")
			}
			if strings.Contains(step.With["build-args"], "secrets.") || strings.Contains(step.With["build-args"], "TOKEN") {
				t.Fatal("credentials must never be passed as build arguments")
			}
			if !strings.Contains(step.With["cache-to"], "scope=release") || !strings.Contains(step.With["cache-to"], "version=2") {
				t.Fatal("release cache must use its own GHA v2 scope")
			}
		}
	}
	if !foundBuild {
		t.Fatal("missing publication step")
	}
	if !foundTags {
		t.Fatal("missing release tag metadata step")
	}
}

func TestMakeChecksDiscoverAllPackagesWithoutFormattingSources(t *testing.T) {
	makefile := repositoryFile(t, "Makefile")
	if !strings.Contains(makefile, ".DEFAULT_GOAL := build") {
		t.Fatal("bare make must preserve the existing build entrypoint")
	}
	for target, commands := range map[string][]string{
		"format-check": {"gofmt -l", "exit 1"},
		"vet":          {"go vet ./..."},
		"test":         {"go test", "./...", "TEST_TIMEOUT"},
		"race":         {"go test -race", "./...", "TEST_TIMEOUT"},
		"cross-build":  {"CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64", "GOARCH=arm64", "GOARCH=arm", "GOARM=7", "$(MAKE) build"},
	} {
		t.Run(target, func(t *testing.T) {
			recipe := makeRecipe(t, makefile, target)
			for _, command := range commands {
				if !strings.Contains(recipe, command) {
					t.Errorf("%s must include %q", target, command)
				}
			}
			if target == "format-check" && strings.Contains(recipe, "-w") {
				t.Fatal("format-check must fail without changing source files")
			}
		})
	}
}

func makeRecipe(t *testing.T, makefile, target string) string {
	t.Helper()
	lines := strings.Split(makefile, "\n")
	for index, line := range lines {
		if strings.HasPrefix(line, target+":") {
			var recipe []string
			for _, next := range lines[index+1:] {
				if !strings.HasPrefix(next, "\t") {
					break
				}
				recipe = append(recipe, next)
			}
			return strings.Join(recipe, "\n")
		}
	}
	t.Fatalf("missing Make target %s", target)
	return ""
}
