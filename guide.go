package promptrepo

import "context"

// GuideReader is optional; existing Client implementations remain compatible.
type GuideReader interface {
	ReadGuide(context.Context, GuideRequest) (GuideContent, error)
}

type GuideRequest struct {
	Ref              string `json:"ref"`
	Role             string `json:"role,omitempty"`
	Section          string `json:"section,omitempty"`
	ExpectedRevision string `json:"expected_revision,omitempty"`
	ExpectedSnapshot string `json:"expected_snapshot,omitempty"`
	ExpectedDigest   string `json:"expected_digest,omitempty"`
}

// Body is explicit document access and must not enter ordinary envelopes or logs.
type GuideContent struct {
	Ref               string           `json:"ref"`
	Role              string           `json:"role"`
	Snapshot          SnapshotMetadata `json:"snapshot"`
	Path              string           `json:"path"`
	Digest            string           `json:"digest"`
	Bytes             int              `json:"bytes"`
	Consistency       string           `json:"consistency"`
	Section           string           `json:"section,omitempty"`
	AvailableSections []string         `json:"available_sections,omitempty"`
	ContentDigest     string           `json:"content_digest,omitempty"`
	ContentBytes      int              `json:"content_bytes,omitempty"`
	Body              string           `json:"-"`
}

const MaxGuideBytes = 256 << 10
