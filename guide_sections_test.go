package promptrepo

import "testing"

func TestGuideSections(t *testing.T) {
	body := "<!-- guide:begin overview global -->\nIntro\n<!-- guide:end -->\n<!-- guide:begin inputs main -->\nMain\n```text\n<!-- guide:begin checks main -->\n```\n<!-- guide:end -->\n<!-- guide:begin inputs other -->\nOther\n<!-- guide:end -->\n"
	value, available, err := SelectGuideSection(body, "main", "inputs")
	if err != nil || value != "Main\n```text\n<!-- guide:begin checks main -->\n```\n" || len(available) != 3 {
		t.Fatal("section mismatch", err)
	}
	full, _, err := SelectGuideSection(body, "main", "")
	if err != nil || full != body {
		t.Fatal("full guide changed")
	}
	for _, r := range []struct{ body, role, section, code string }{{"old guide", "main", "inputs", "GUIDE_SECTION_UNAVAILABLE"}, {body, "missing", "inputs", "GUIDE_SECTION_UNAVAILABLE"}, {body, "main", "unknown", "GUIDE_SECTION_INVALID"}, {"<!-- guide:begin inputs main -->", "main", "inputs", "GUIDE_SECTIONS_INVALID"}, {body + "<!-- guide:begin inputs main -->\n<!-- guide:end -->", "main", "inputs", "GUIDE_SECTIONS_INVALID"}} {
		if _, _, e := SelectGuideSection(r.body, r.role, r.section); ErrorCode(e) != r.code {
			t.Fatal("unexpected error", e)
		}
	}
}

func TestLegacyFullGuideIgnoresMalformedSectionMarkers(t *testing.T) {
	body := "Legacy text\n<!-- guide:end -->\n"
	full, sections, err := SelectGuideSection(body, "main", "")
	if err != nil || full != body || len(sections) != 1 || sections[0] != "full" {
		t.Fatal("old full-guide behavior changed")
	}
	if _, _, err = SelectGuideSection(body, "main", "inputs"); ErrorCode(err) != "GUIDE_SECTIONS_INVALID" {
		t.Fatal("malformed section accepted")
	}
}
