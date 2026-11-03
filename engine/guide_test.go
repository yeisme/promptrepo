package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeisme/promptrepo"
	"github.com/yeisme/promptrepo/source"
)

func TestGuideSourcesAndPinnedRead(t *testing.T) {
	for _, kind := range []string{"file", "git", "git-symlink", "s3"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			writeFixtureCatalog(t, root)
			guide := filepath.Join(root, "solutions/audio/podcast-narration/docs/README.md")
			if err := os.MkdirAll(filepath.Dir(guide), 0700); err != nil {
				t.Fatal(err)
			}
			const content = "# Synthetic guide\nNo provider execution.\n"
			if err := os.WriteFile(guide, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			address := "file://" + root
			if strings.HasPrefix(kind, "git") {
				if kind == "git-symlink" {
					if err := os.Remove(guide); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink("../../../../catalog.json", guide); err != nil {
						t.Fatal(err)
					}
				}
				for _, args := range [][]string{{"init", root}, {"-C", root, "add", "."}, {"-C", root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "fixture"}} {
					if err := exec.Command("git", args...).Run(); err != nil {
						t.Fatal(err)
					}
				}
				address = "git+file://" + root
			}
			if kind == "s3" {
				server := httptest.NewServer(http.StripPrefix("/bucket/", http.FileServer(http.Dir(root))))
				defer server.Close()
				address = "s3://bucket?endpoint=" + url.QueryEscape(server.URL) + "&path_style=true"
			}
			m, err := New(Options{ConfigRoot: t.TempDir(), CacheRoot: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if _, err = m.AddRepository(ctx, promptrepo.AddRepositoryRequest{Profile: promptrepo.RepositoryProfile{ID: "official", Source: address}}); err != nil {
				t.Fatal(err)
			}
			receipt, err := m.SyncRepositories(ctx, promptrepo.SyncRequest{All: true})
			if err != nil || receipt.Results[0].State != "ready" {
				t.Fatal("sync failed", err)
			}
			req := promptrepo.GuideRequest{Ref: "promptrepo://official/audio/podcast-narration@1.0.0?locale=zh-CN", Role: "main"}
			g, err := m.ReadGuide(ctx, req)
			if kind == "git-symlink" {
				if err == nil {
					t.Fatal("Git symlink accepted")
				}
				return
			}
			if err != nil || g.Body != content {
				t.Fatal("guide unavailable", err)
			}
			wire, _ := json.Marshal(g)
			if strings.Contains(string(wire), content) || strings.Contains(string(wire), "No provider") {
				t.Fatal("guide body leaked")
			}
			req.ExpectedRevision = g.Snapshot.Revision
			req.ExpectedSnapshot = g.Snapshot.Digest
			req.ExpectedDigest = g.Digest
			if err = os.WriteFile(guide, []byte("Changed guide"), 0600); err != nil {
				t.Fatal(err)
			}
			_, err = m.ReadGuide(ctx, req)
			if kind == "git" {
				if err != nil {
					t.Fatal("git did not retain original commit", err)
				}
			} else if promptrepo.ErrorCode(err) != "GUIDE_STALE" {
				t.Fatal("changed body was accepted", err)
			}
			req.ExpectedSnapshot = "sha256:wrong"
			if _, err = m.ReadGuide(ctx, req); promptrepo.ErrorCode(err) != "GUIDE_STALE" {
				t.Fatal("changed snapshot accepted")
			}
			if kind != "file" {
				return
			}
			req.ExpectedRevision = ""
			req.ExpectedSnapshot = ""
			req.ExpectedDigest = ""
			for _, body := range [][]byte{nil, []byte{0xff}, []byte(strings.Repeat("x", promptrepo.MaxGuideBytes+1))} {
				if err = os.WriteFile(guide, body, 0600); err != nil {
					t.Fatal(err)
				}
				if _, err = m.ReadGuide(ctx, req); err == nil {
					t.Fatal("invalid guide accepted")
				}
			}
			if err = os.Remove(guide); err != nil {
				t.Fatal(err)
			}
			if _, err = m.ReadGuide(ctx, req); promptrepo.ErrorCode(err) != "GUIDE_NOT_FOUND" {
				t.Fatal("missing guide not classified", err)
			}
			if err = os.Symlink(filepath.Join(root, "catalog.json"), guide); err != nil {
				t.Fatal(err)
			}
			if _, err = m.ReadGuide(ctx, req); err == nil {
				t.Fatal("symlink accepted")
			}
			m.sources = source.NewRegistry(noGuideSource{})
			if _, err = m.ReadGuide(ctx, req); promptrepo.ErrorCode(err) != "GUIDE_UNSUPPORTED" {
				t.Fatal("unsupported adapter not classified", err)
			}
			req.Ref = "promptrepo://official/../podcast-narration@1.0.0?locale=en"
			if _, err = m.ReadGuide(ctx, req); err == nil {
				t.Fatal("traversal accepted")
			}
		})
	}
}

// An existing adapter without companion support remains source-compatible.
type noGuideSource struct{}

func (noGuideSource) Kind() string { return "file" }
func (noGuideSource) Sync(ctx context.Context, p promptrepo.RepositoryProfile, c string) (source.SyncResult, error) {
	return source.LocalAdapter{}.Sync(ctx, p, c)
}
func (noGuideSource) ReadTemplate(ctx context.Context, p promptrepo.RepositoryProfile, s promptrepo.SnapshotMetadata, t promptrepo.TemplateRole, c string) ([]byte, error) {
	return source.LocalAdapter{}.ReadTemplate(ctx, p, s, t, c)
}
