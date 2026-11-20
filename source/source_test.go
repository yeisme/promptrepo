package source

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/yeisme/promptrepo"
)

func TestLocalAdapterReadsCatalog(t *testing.T) {
	root := t.TempDir()
	catalog := promptrepo.Catalog{
		SchemaVersion: promptrepo.CatalogSchemaVersion,
		Repository:    promptrepo.RepositoryMetadata{ID: "fixture", DefaultLocale: "zh-CN", TaxonomyVersion: "v1"},
		GeneratedAt:   time.Unix(1, 0).UTC(),
		Solutions:     []promptrepo.Solution{{PackageID: "audio", ID: "podcast", Version: "1.0.0", Category: "audio", Rights: "internal", Maturity: "first-support", Locales: map[string]promptrepo.LocalizedText{"zh-CN": {Title: "中文播客旁白", Summary: "生成自然旁白"}}}},
	}
	digest, err := promptrepo.CanonicalCatalogDigest(catalog)
	if err != nil {
		t.Fatal(err)
	}
	catalog.Digest = digest
	payload, _ := json.Marshal(catalog)
	if err := os.WriteFile(filepath.Join(root, "catalog.json"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := (LocalAdapter{}).Sync(context.Background(), promptrepo.RepositoryProfile{Source: (&url.URL{Scheme: "file", Path: root}).String()}, "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Catalog.Digest != digest || len(result.Catalog.Solutions) != 1 {
		t.Fatalf("result: %+v", result)
	}
}

func TestGitRemoteNormalization(t *testing.T) {
	tests := map[string]string{
		"github://yeisme/prompt-templates":                  "https://github.com/yeisme/prompt-templates.git",
		"https://github.com/yeisme/prompt-templates":        "https://github.com/yeisme/prompt-templates.git",
		"https://github.com/yeisme/prompt-templates.git":    "https://github.com/yeisme/prompt-templates.git",
		"github.com/yeisme/prompt-templates":                "https://github.com/yeisme/prompt-templates.git",
		"http://git.example.com/group/prompt-templates.git": "http://git.example.com/group/prompt-templates.git",
		"ssh://git@github.com/yeisme/prompt-templates.git":  "ssh://git@github.com/yeisme/prompt-templates.git",
		"git@github.com:yeisme/prompt-templates.git":        "git@github.com:yeisme/prompt-templates.git",
		"git+https://git.example.com/group/repository.git":  "https://git.example.com/group/repository.git",
		"git+ssh://git@example.com/group/repository.git":    "ssh://git@example.com/group/repository.git",
	}
	for source, want := range tests {
		t.Run(source, func(t *testing.T) {
			kind, err := DetectKind(source)
			if err != nil || kind != "git" {
				t.Fatalf("kind: %q, error: %v", kind, err)
			}
			remote, err := normalizeGitRemote(source)
			if err != nil {
				t.Fatal(err)
			}
			if remote != want {
				t.Fatalf("remote: %s, want %s", remote, want)
			}
		})
	}
}

func TestGitRemoteValidationRejectsUnsafeSources(t *testing.T) {
	sources := []string{
		"https://token@github.com/yeisme/prompt-templates",
		"https://github.com/yeisme/prompt-templates?token=secret",
		"https://github.com/yeisme/prompt-templates#main",
		"ssh://git:password@github.com/yeisme/prompt-templates.git",
		"https://github.com/yeisme/prompt-templates/tree/main",
		"https://github.com/",
		"github.com/yeisme/prompt-templates/tree/main",
		"https://github.com/yeisme/prompt-templates\n",
	}
	for _, source := range sources {
		t.Run(source, func(t *testing.T) {
			if _, err := DetectKind(source); promptrepo.ErrorCode(err) != promptrepo.CodeInvalidRequest {
				t.Fatalf("error: %v", err)
			}
		})
	}
}

func TestGitAdapterPinsExactCommit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}
	repositoryRoot := t.TempDir()
	writeTestCatalog(t, repositoryRoot)
	runTestGit(t, repositoryRoot, "init", "-b", "main")
	runTestGit(t, repositoryRoot, "config", "user.name", "Prompt Repo Test")
	runTestGit(t, repositoryRoot, "config", "user.email", "promptrepo@example.invalid")
	runTestGit(t, repositoryRoot, "add", ".")
	runTestGit(t, repositoryRoot, "commit", "-m", "catalog fixture")
	cacheRoot := t.TempDir()
	profile := promptrepo.RepositoryProfile{Source: "git+" + (&url.URL{Scheme: "file", Path: repositoryRoot}).String(), Revision: "main"}
	result, err := (GitAdapter{}).Sync(context.Background(), profile, cacheRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Revision) != 40 || result.Catalog.Repository.ID != "fixture" {
		t.Fatalf("result: %+v", result)
	}
	payload, err := (GitAdapter{}).ReadTemplate(context.Background(), profile, promptrepo.SnapshotMetadata{Revision: result.Revision}, result.Catalog.Solutions[0].Templates[0], cacheRoot)
	if err != nil || string(payload) != testTemplateBody {
		t.Fatalf("template: %q, %v", payload, err)
	}
	companionPayload, err := (GitAdapter{}).ReadCompanion(context.Background(), profile, promptrepo.SnapshotMetadata{Revision: result.Revision}, "contracts/main.zh-CN.json", cacheRoot)
	if err != nil || len(companionPayload) == 0 {
		t.Fatalf("companion: %q, %v", companionPayload, err)
	}
}

func TestS3AdapterReadsPathStyleCatalog(t *testing.T) {
	catalog := testCatalog(t)
	payload, _ := json.Marshal(catalog)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/prompt-bucket/catalog/catalog.json":
			writer.Header().Set("ETag", `"fixture-etag"`)
			_, _ = writer.Write(payload)
		case "/prompt-bucket/catalog/prompts/main.zh-CN.md":
			_, _ = writer.Write([]byte(testTemplateBody))
		case "/prompt-bucket/catalog/contracts/main.zh-CN.json":
			_, _ = writer.Write([]byte(`{"schema_version":"promptrepo.template-contract.v0.1"}`))
		default:
			t.Fatalf("path: %s", request.URL.Path)
		}
	}))
	defer server.Close()
	sourceURI := "s3://prompt-bucket/catalog?endpoint=" + url.QueryEscape(server.URL) + "&path_style=true"
	result, err := (S3Adapter{HTTPClient: server.Client()}).Sync(context.Background(), promptrepo.RepositoryProfile{Source: sourceURI}, "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Revision != "s3:fixture-etag" || result.Catalog.Repository.ID != "fixture" {
		t.Fatalf("result: %+v", result)
	}
	templatePayload, err := (S3Adapter{HTTPClient: server.Client()}).ReadTemplate(context.Background(), promptrepo.RepositoryProfile{Source: sourceURI}, promptrepo.SnapshotMetadata{Revision: result.Revision}, result.Catalog.Solutions[0].Templates[0], "")
	if err != nil || string(templatePayload) != testTemplateBody {
		t.Fatalf("template: %q, %v", templatePayload, err)
	}
	companionPayload, err := (S3Adapter{HTTPClient: server.Client()}).ReadCompanion(context.Background(), promptrepo.RepositoryProfile{Source: sourceURI}, promptrepo.SnapshotMetadata{Revision: result.Revision}, "contracts/main.zh-CN.json", "")
	if err != nil || len(companionPayload) == 0 {
		t.Fatalf("companion: %q, %v", companionPayload, err)
	}
}

func TestCompanionReadersFailClosed(t *testing.T) {
	root := t.TempDir()
	profile := promptrepo.RepositoryProfile{Source: (&url.URL{Scheme: "file", Path: root}).String()}
	if _, err := (LocalAdapter{}).ReadCompanion(context.Background(), profile, promptrepo.SnapshotMetadata{}, "../private.json", ""); promptrepo.ErrorCode(err) != promptrepo.CodeInvalidRequest {
		t.Fatalf("local traversal error: %v", err)
	}
	contracts := filepath.Join(root, "contracts")
	if err := os.MkdirAll(contracts, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "private.json")
	if err := os.WriteFile(outside, []byte(`{"private":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(contracts, "main.zh-CN.json")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	if _, err := (LocalAdapter{}).ReadCompanion(context.Background(), profile, promptrepo.SnapshotMetadata{}, "contracts/main.zh-CN.json", ""); promptrepo.ErrorCode(err) != promptrepo.CodeNotFound {
		t.Fatalf("local symlink error: %v", err)
	}

	if _, err := (GitAdapter{}).ReadCompanion(context.Background(), promptrepo.RepositoryProfile{}, promptrepo.SnapshotMetadata{Revision: "main"}, "contracts/main.zh-CN.json", t.TempDir()); promptrepo.ErrorCode(err) != promptrepo.CodeInvalidRequest {
		t.Fatalf("git mutable snapshot error: %v", err)
	}

	s3Profile := promptrepo.RepositoryProfile{Source: "s3://prompt-bucket/catalog", CredentialRef: "yeisme-credential://prompt/s3"}
	if _, err := (S3Adapter{}).ReadCompanion(context.Background(), s3Profile, promptrepo.SnapshotMetadata{}, "contracts/main.zh-CN.json", ""); promptrepo.ErrorCode(err) != promptrepo.CodeAuthRequired {
		t.Fatalf("s3 credential boundary error: %v", err)
	}
}

func TestGitCompanionChecksBlobSizeBeforeRead(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}
	repositoryRoot := t.TempDir()
	writeTestCatalog(t, repositoryRoot)
	if err := os.WriteFile(filepath.Join(repositoryRoot, "contracts", "main.zh-CN.json"), bytes.Repeat([]byte{'x'}, maxCompanionBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, repositoryRoot, "init", "-b", "main")
	runTestGit(t, repositoryRoot, "config", "user.name", "Prompt Repo Test")
	runTestGit(t, repositoryRoot, "config", "user.email", "promptrepo@example.invalid")
	runTestGit(t, repositoryRoot, "add", ".")
	runTestGit(t, repositoryRoot, "commit", "-m", "oversized companion fixture")
	cacheRoot := t.TempDir()
	profile := promptrepo.RepositoryProfile{Source: "git+" + (&url.URL{Scheme: "file", Path: repositoryRoot}).String(), Revision: "main"}
	result, err := (GitAdapter{}).Sync(context.Background(), profile, cacheRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (GitAdapter{}).ReadCompanion(context.Background(), profile, promptrepo.SnapshotMetadata{Revision: result.Revision}, "contracts/main.zh-CN.json", cacheRoot); promptrepo.ErrorCode(err) != promptrepo.CodeInvalidRequest {
		t.Fatalf("oversized Git companion error: %v", err)
	}
}

func writeTestCatalog(t *testing.T, root string) {
	t.Helper()
	catalog := testCatalog(t)
	if err := os.MkdirAll(filepath.Join(root, "prompts"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "prompts", "main.zh-CN.md"), []byte(testTemplateBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "contracts"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "contracts", "main.zh-CN.json"), []byte(`{"schema_version":"promptrepo.template-contract.v0.1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(catalog)
	if err := os.WriteFile(filepath.Join(root, "catalog.json"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
}

func testCatalog(t *testing.T) promptrepo.Catalog {
	t.Helper()
	templateDigest := sha256.Sum256([]byte(testTemplateBody))
	catalog := promptrepo.Catalog{
		SchemaVersion: promptrepo.CatalogSchemaVersion,
		Repository:    promptrepo.RepositoryMetadata{ID: "fixture", DefaultLocale: "zh-CN", TaxonomyVersion: "v1"},
		GeneratedAt:   time.Unix(1, 0).UTC(),
		Solutions:     []promptrepo.Solution{{PackageID: "audio", ID: "podcast", Version: "1.0.0", Category: "audio", Rights: "internal", Maturity: "first-support", Locales: map[string]promptrepo.LocalizedText{"zh-CN": {Title: "中文播客旁白", Summary: "生成自然旁白"}}, Templates: []promptrepo.TemplateRole{{Role: "main", Locale: "zh-CN", Path: "prompts/main.zh-CN.md", Digest: "sha256:" + hex.EncodeToString(templateDigest[:])}}}},
	}
	digest, err := promptrepo.CanonicalCatalogDigest(catalog)
	if err != nil {
		t.Fatal(err)
	}
	catalog.Digest = digest
	return catalog
}

const testTemplateBody = "# 中文播客旁白\n\n请生成自然旁白。\n"

func runTestGit(t *testing.T, directory string, args ...string) {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = directory
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}

func TestLocalAdapterToleratesSolutionExtensions(t *testing.T) {
	root := t.TempDir()
	catalog := promptrepo.Catalog{
		SchemaVersion: promptrepo.CatalogSchemaVersion,
		Repository:    promptrepo.RepositoryMetadata{ID: "fixture", DefaultLocale: "en", TaxonomyVersion: "v1"},
		GeneratedAt:   time.Unix(1, 0).UTC(),
		Solutions:     []promptrepo.Solution{{PackageID: "image", ID: "human-realtexture", Version: "1.0.0", Category: "image", Rights: "internal", Maturity: "exploratory", Locales: map[string]promptrepo.LocalizedText{"en": {Title: "Human realtexture", Summary: "Bilingual recipe extension"}}}},
	}
	digest, err := promptrepo.CanonicalCatalogDigest(catalog)
	if err != nil {
		t.Fatal(err)
	}
	catalog.Digest = digest
	payload, err := json.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	// A publisher may attach a per-solution payload this SDK does not model.
	var document map[string]json.RawMessage
	if err := json.Unmarshal(payload, &document); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(document["solutions"], &rows); err != nil {
		t.Fatal(err)
	}
	rows[0]["realtexture_recipe"] = json.RawMessage(`{"negative_blacklist":[{"id":"face_identity_drift","zh-CN":"脸与身份漂移","en":"Face and identity drift"}]}`)
	document["solutions"], err = json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	extended, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "catalog.json"), extended, 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := (LocalAdapter{}).Sync(context.Background(), promptrepo.RepositoryProfile{Source: (&url.URL{Scheme: "file", Path: root}).String()}, "")
	if err != nil {
		t.Fatalf("solution-level extension must not fail the whole catalog: %v", err)
	}
	if len(result.Catalog.Solutions) != 1 || result.Catalog.Digest != digest {
		t.Fatalf("unexpected catalog: %+v", result.Catalog)
	}
}

func TestLocalAdapterRejectsUnknownTopLevelField(t *testing.T) {
	root := t.TempDir()
	catalog := promptrepo.Catalog{
		SchemaVersion: promptrepo.CatalogSchemaVersion,
		Repository:    promptrepo.RepositoryMetadata{ID: "fixture", DefaultLocale: "en", TaxonomyVersion: "v1"},
		GeneratedAt:   time.Unix(1, 0).UTC(),
		Solutions:     []promptrepo.Solution{{PackageID: "audio", ID: "podcast", Version: "1.0.0", Category: "audio", Rights: "internal", Maturity: "first-support", Locales: map[string]promptrepo.LocalizedText{"en": {Title: "Podcast", Summary: "Narration"}}}},
	}
	digest, err := promptrepo.CanonicalCatalogDigest(catalog)
	if err != nil {
		t.Fatal(err)
	}
	catalog.Digest = digest
	payload, err := json.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(payload, &document); err != nil {
		t.Fatal(err)
	}
	// Top-level typos are real breakage, not publisher extension: keep failing.
	document["solutionss"] = json.RawMessage(`[]`)
	broken, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "catalog.json"), broken, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (LocalAdapter{}).Sync(context.Background(), promptrepo.RepositoryProfile{Source: (&url.URL{Scheme: "file", Path: root}).String()}, ""); err == nil {
		t.Fatal("unknown top-level field must be rejected")
	}
}
