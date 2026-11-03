package engine

import (
	"context"
	"unicode/utf8"

	"github.com/yeisme/promptrepo"
	"github.com/yeisme/promptrepo/source"
)

var _ promptrepo.GuideReader = (*Manager)(nil)

func (m *Manager) ReadGuide(ctx context.Context, request promptrepo.GuideRequest) (promptrepo.GuideContent, error) {
	d, err := m.resolveTemplateDetails(ctx, request.Ref, "", request.Role)
	if err != nil {
		return promptrepo.GuideContent{}, err
	}
	snapshot := d.resolved.Snapshot
	if request.ExpectedRevision != "" && request.ExpectedRevision != snapshot.Revision || request.ExpectedSnapshot != "" && request.ExpectedSnapshot != snapshot.Digest {
		return promptrepo.GuideContent{}, promptrepo.NewError("GUIDE_STALE", "Guide snapshot changed; discover the guide again.", false, nil)
	}
	// IDs come from the validated exact reference, never a caller-provided path.
	ref, err := promptrepo.ParseRef(d.resolved.Ref)
	if err != nil {
		return promptrepo.GuideContent{}, err
	}
	path := "solutions/" + ref.PackageID + "/" + ref.SolutionID + "/docs/README.md"
	adapter, err := m.sources.Resolve(d.profile.Source)
	if err != nil {
		return promptrepo.GuideContent{}, err
	}
	reader, ok := adapter.(source.CompanionReader)
	if !ok {
		return promptrepo.GuideContent{}, promptrepo.NewError("GUIDE_UNSUPPORTED", "This source cannot read guides.", false, nil)
	}
	body, err := reader.ReadCompanion(ctx, d.profile, snapshot, path, m.cacheRoot)
	if err != nil {
		if promptrepo.ErrorCode(err) == promptrepo.CodeNotFound {
			return promptrepo.GuideContent{}, promptrepo.NewError("GUIDE_NOT_FOUND", "This snapshot has no solution guide.", false, nil)
		}
		return promptrepo.GuideContent{}, err
	}
	if len(body) == 0 || len(body) > promptrepo.MaxGuideBytes || !utf8.Valid(body) {
		return promptrepo.GuideContent{}, promptrepo.NewError("GUIDE_INVALID", "Guide must be bounded UTF-8 Markdown.", false, nil)
	}
	digest := promptrepo.PromptBytesDigest(body)
	if request.ExpectedDigest != "" && request.ExpectedDigest != digest {
		return promptrepo.GuideContent{}, promptrepo.NewError("GUIDE_STALE", "Guide content changed; discover the guide again.", false, nil)
	}
	selected, sections, err := promptrepo.SelectGuideSection(string(body), d.template.Role, request.Section)
	if err != nil {
		return promptrepo.GuideContent{}, err
	}
	section := request.Section
	if section == "" {
		section = "full"
	}
	return promptrepo.GuideContent{Ref: d.resolved.Ref, Role: d.template.Role, Snapshot: snapshot, Path: path, Digest: digest, Bytes: len(body), Consistency: contractConsistency(d.profile.SourceKind), Body: selected, Section: section, AvailableSections: sections, ContentDigest: promptrepo.PromptBytesDigest([]byte(selected)), ContentBytes: len(selected)}, nil
}
